package kittyd

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/creack/pty"
	"github.com/gin-gonic/gin"
	"github.com/ginmills/ginmill"
	"github.com/gjchentw/go-kittyd/frontend"
	"github.com/gorilla/websocket"
)

// Terminal defines the interface for a terminal session.
type Terminal interface {
	io.ReadWriteCloser
	Resize(rows, cols int) error
}

// SessionFactory creates a new terminal session.
type SessionFactory func() (Terminal, error)

// Logger defines a simple interface for logging, compatible with std log and zerolog.
type Logger interface {
	Printf(format string, v ...interface{})
}

type Config struct {
	SessionFactory SessionFactory
	// OnReload is called when SIGHUP is received.
	OnReload func()
	// Dist is the filesystem for static assets (Ghostty).
	Dist http.FileSystem
	// Logger is the logger instance.
	Logger Logger
}

// getConfig returns a Config with default values if they are not provided.
func getConfig(cfg Config) Config {
	if cfg.SessionFactory == nil {
		cfg.SessionFactory = func() (Terminal, error) {
			return NewEchoTerminal(), nil
		}
	}
	if cfg.Dist == nil {
		cfg.Dist = frontend.GetFileSystem()
	}
	if cfg.Logger == nil {
		cfg.Logger = log.Default()
	}
	return cfg
}

var upgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool {
		return true
	},
}

// HandleWebsocket for GET /ws (WebSocket terminal)
func (cfg Config) HandleWebsocket(c *gin.Context) {
	conn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		log.Printf("Failed to upgrade websocket: %v", err)
		return
	}
	defer conn.Close()

	if cfg.SessionFactory == nil {
		cfg.Logger.Printf("SessionFactory is nil")
		return
	}

	term, err := cfg.SessionFactory()
	if err != nil {
		cfg.Logger.Printf("Failed to create terminal session: %v", err)
		conn.WriteMessage(websocket.TextMessage, []byte("Failed to create terminal: "+err.Error()))
		return
	}
	defer term.Close()

	var wg sync.WaitGroup
	wg.Add(2)

	// Terminal -> Websocket (Binary)
	go func() {
		defer wg.Done()
		buf := make([]byte, 4096)
		for {
			n, err := term.Read(buf)
			if err != nil {
				if err != io.EOF {
					log.Printf("Read from terminal failed: %v", err)
				}
				break
			}
			err = conn.WriteMessage(websocket.BinaryMessage, buf[:n])
			if err != nil {
				log.Printf("Write to websocket failed: %v", err)
				break
			}
		}
	}()

	// Websocket -> Terminal (Binary) & Control (Text)
	go func() {
		defer wg.Done()
		for {
			messageType, data, err := conn.ReadMessage()
			if err != nil {
				if websocket.IsUnexpectedCloseError(err, websocket.CloseGoingAway, websocket.CloseAbnormalClosure) {
					log.Printf("Websocket closed unexpected: %v", err)
				}
				break
			}

			if messageType == websocket.BinaryMessage {
				_, err = term.Write(data)
				if err != nil {
					cfg.Logger.Printf("Write to terminal failed: %v", err)
					break
				}
			} else if messageType == websocket.TextMessage {
				var msg resizeMsg
				if err := json.Unmarshal(data, &msg); err == nil {
					if msg.Type == "resize" {
						term.Resize(msg.Rows, msg.Cols)
					}
				}
			}
		}
	}()

	wg.Wait()
}

// HandleDist for GET /dist/*filepath (Ghostty assets)
func (cfg Config) HandleDist(c *gin.Context) {
	// Strip the "/dist" prefix for the file server
	staticServer := http.StripPrefix("/dist", http.FileServer(cfg.Dist))
	staticServer.ServeHTTP(c.Writer, c.Request)
}

// Start initializes and runs the kittyd server.
// It handles POSIX signals:
// - SIGINT, SIGTERM: Graceful shutdown.
// - SIGHUP: Trigger OnReload callback.
func Start(addr string, cfg Config) error {
	r := gin.Default()

	// Use IKittyd and Features internally to avoid duplication
	k := New(cfg)
	features := Features(k)
	s := &ginmill.Server{Engine: r}
	s.With(features)

	// Convenience redirect for demo
	r.GET("/", func(c *gin.Context) {
		c.Redirect(http.StatusMovedPermanently, "/dist/")
	})

	// Default address to :8080 (IPv4 and IPv6) if not provided
	if addr == "" {
		addr = ":8080"
	}

	cfg = getConfig(cfg)

	srv := &http.Server{
		Addr:    addr,
		Handler: r,
	}

	// Service connections in a goroutine
	go func() {
		cfg.Logger.Printf("Listening on %s...", addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			cfg.Logger.Printf("listen: %s\n", err)
		}
	}()

	// Wait for interrupt signal to gracefully shutdown the server
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)

	for {
		sig := <-quit
		switch sig {
		case syscall.SIGHUP:
			cfg.Logger.Printf("Received SIGHUP, reloading configuration...")
			if cfg.OnReload != nil {
				cfg.OnReload()
			}
		case syscall.SIGINT, syscall.SIGTERM:
			cfg.Logger.Printf("Shutting down server...")

			// The context is used to inform the server it has 5 seconds to finish
			// the request it is currently handling
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()

			if err := srv.Shutdown(ctx); err != nil {
				cfg.Logger.Printf("Server forced to shutdown: %v", err)
				return err
			}
			cfg.Logger.Printf("Server exiting")
			return nil
		}
	}
}

type resizeMsg struct {
	Type string `json:"type"`
	Rows int    `json:"rows"`
	Cols int    `json:"cols"`
}

// OSCommandTerminal is a concrete implementation of Terminal using os/exec and PTY.
type OSCommandTerminal struct {
	ptmx *os.File
	cmd  *exec.Cmd
}

func NewOSCommandTerminal(cmd *exec.Cmd) (*OSCommandTerminal, error) {
	cmd.Env = append(os.Environ(), "TERM=xterm-kitty")
	ptmx, err := pty.Start(cmd)
	if err != nil {
		return nil, err
	}
	return &OSCommandTerminal{ptmx: ptmx, cmd: cmd}, nil
}

func (t *OSCommandTerminal) Read(p []byte) (int, error) {
	return t.ptmx.Read(p)
}

func (t *OSCommandTerminal) Write(p []byte) (int, error) {
	return t.ptmx.Write(p)
}

func (t *OSCommandTerminal) Close() error {
	_ = t.ptmx.Close()
	_ = t.cmd.Process.Kill()
	return t.cmd.Wait()
}

func (t *OSCommandTerminal) Resize(rows, cols int) error {
	ws := struct {
		Row uint16
		Col uint16
		X   uint16
		Y   uint16
	}{uint16(rows), uint16(cols), 0, 0}

	_, _, errno := syscall.Syscall(
		syscall.SYS_IOCTL,
		t.ptmx.Fd(),
		syscall.TIOCSWINSZ,
		uintptr(unsafe.Pointer(&ws)),
	)
	if errno != 0 {
		return errno
	}
	return nil
}
