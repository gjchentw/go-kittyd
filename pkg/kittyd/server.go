package kittyd

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/creack/pty"
	"github.com/gin-gonic/gin"
	"github.com/ginmills/ginmill"
	"github.com/gorilla/websocket"

	"github.com/gjchentw/go-kittyd/frontend"
)

// Terminal defines the interface for a terminal session.
type Terminal interface {
	io.ReadWriteCloser
	Resize(rows, cols int) error
}

// SessionFactory creates a new terminal session.
type SessionFactory func() (Terminal, error)

// SessionInfo carries negotiated WebSocket connection metadata for terminal session creation.
type SessionInfo struct {
	// Subprotocol is the WebSocket subprotocol negotiated during the HTTP 101 upgrade, or "" if none.
	Subprotocol string
}

// SessionFactoryWithInfo creates a new terminal session using negotiated WebSocket connection metadata.
type SessionFactoryWithInfo func(info SessionInfo) (Terminal, error)

// Logger defines a simple interface for logging, compatible with std log and zerolog.
type Logger interface {
	Printf(format string, v ...any)
}

const (
	defaultPingInterval = 30 * time.Second
	defaultWriteTimeout = 10 * time.Second
)

type Config struct {
	SessionFactory SessionFactory
	// SessionFactoryWithInfo creates a new terminal session with negotiated WebSocket metadata.
	// When non-nil, it takes precedence over SessionFactory.
	SessionFactoryWithInfo SessionFactoryWithInfo
	// OnReload is called when SIGHUP is received.
	OnReload func()
	// Dist is the filesystem for static assets (Ghostty / xterm.js frontend assets).
	Dist http.FileSystem
	// Logger is the logger instance.
	Logger Logger
	// CheckOrigin validates the WebSocket upgrade request Origin header.
	// When nil, gorilla/websocket's default same-origin check is enforced.
	CheckOrigin func(r *http.Request) bool
	// Subprotocols lists supported WebSocket subprotocols in server preference order.
	// When empty, Sec-WebSocket-Protocol is omitted from upgrade responses.
	Subprotocols []string
	// PingInterval controls how often the server sends RFC 6455 Ping frames.
	// Zero defaults to 30s; negative disables keepalive pings and read deadlines.
	PingInterval time.Duration
	// PongTimeout bounds how long the server waits for a Pong or client frame when keepalive is enabled.
	// Non-positive defaults to 2 * PingInterval.
	PongTimeout time.Duration
	// WriteTimeout bounds each WebSocket write (Binary and Ping frames).
	// Zero defaults to 10s; negative disables write deadlines.
	WriteTimeout time.Duration
	// UI configures browser terminal presentation, fixed-grid scaling, and theme.
	// Zero values preserve the default dynamic FitAddon terminal appearance.
	UI UIConfig
}

// getConfig returns a Config with default values if they are not provided.
func getConfig(cfg Config) Config {
	if cfg.SessionFactory == nil && cfg.SessionFactoryWithInfo == nil {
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
	cfg.Subprotocols = slices.Clone(cfg.Subprotocols)
	return cfg
}

func (cfg Config) logger() Logger {
	if cfg.Logger != nil {
		return cfg.Logger
	}
	return log.Default()
}

func (cfg Config) createSession(subprotocol string) (term Terminal, configured bool, err error) {
	if cfg.SessionFactoryWithInfo != nil {
		term, err = cfg.SessionFactoryWithInfo(SessionInfo{Subprotocol: subprotocol})
		return term, true, err
	}
	if cfg.SessionFactory != nil {
		term, err = cfg.SessionFactory()
		return term, true, err
	}
	return nil, false, nil
}

func (cfg Config) resolveTimeouts() (pingInterval, pongTimeout, writeTimeout time.Duration) {
	switch {
	case cfg.PingInterval == 0:
		pingInterval = defaultPingInterval
	case cfg.PingInterval > 0:
		pingInterval = cfg.PingInterval
	}
	if pingInterval > 0 {
		if cfg.PongTimeout > 0 {
			pongTimeout = cfg.PongTimeout
		} else {
			pongTimeout = 2 * pingInterval
		}
	}
	switch {
	case cfg.WriteTimeout == 0:
		writeTimeout = defaultWriteTimeout
	case cfg.WriteTimeout > 0:
		writeTimeout = cfg.WriteTimeout
	}
	return pingInterval, pongTimeout, writeTimeout
}

type wsConnWriter struct {
	mu           sync.Mutex
	conn         *websocket.Conn
	writeTimeout time.Duration
}

func (w *wsConnWriter) writeMessage(msgType int, data []byte) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.writeTimeout > 0 {
		if err := w.conn.SetWriteDeadline(time.Now().Add(w.writeTimeout)); err != nil {
			return fmt.Errorf("set websocket write deadline: %w", err)
		}
	}
	return w.conn.WriteMessage(msgType, data)
}

// HandleWebsocket for GET /ws (WebSocket terminal)
func (cfg Config) HandleWebsocket(c *gin.Context) {
	logger := cfg.logger()

	upgrader := websocket.Upgrader{
		CheckOrigin:  cfg.CheckOrigin,
		Subprotocols: cfg.Subprotocols,
	}
	conn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		logger.Printf("Failed to upgrade websocket: %v", err)
		return
	}

	term, ok, err := cfg.createSession(conn.Subprotocol())
	if !ok {
		logger.Printf("SessionFactory is nil")
		if cerr := conn.Close(); cerr != nil {
			logger.Printf("Failed to close websocket: %v", cerr)
		}
		return
	}

	pingInterval, pongTimeout, writeTimeout := cfg.resolveTimeouts()
	writer := &wsConnWriter{conn: conn, writeTimeout: writeTimeout}

	if err != nil {
		logger.Printf("Failed to create terminal session: %v", err)
		if werr := writer.writeMessage(websocket.TextMessage, []byte("Failed to create terminal: "+err.Error())); werr != nil {
			logger.Printf("Failed to write error message to websocket: %v", werr)
		}
		if cerr := conn.Close(); cerr != nil {
			logger.Printf("Failed to close websocket: %v", cerr)
		}
		return
	}

	pingStop := make(chan struct{})
	closeSession := sync.OnceFunc(func() {
		close(pingStop)
		if cerr := term.Close(); cerr != nil && !errors.Is(cerr, os.ErrClosed) {
			logger.Printf("Failed to close terminal: %v", cerr)
		}
		if cerr := conn.Close(); cerr != nil && !errors.Is(cerr, net.ErrClosed) {
			logger.Printf("Failed to close websocket: %v", cerr)
		}
	})
	defer closeSession()

	if pongTimeout > 0 {
		if err := conn.SetReadDeadline(time.Now().Add(pongTimeout)); err != nil {
			logger.Printf("Failed to set websocket read deadline: %v", err)
			return
		}
		conn.SetPongHandler(func(string) error {
			return conn.SetReadDeadline(time.Now().Add(pongTimeout))
		})
	}

	var wg sync.WaitGroup
	wg.Add(2)

	go func() {
		defer wg.Done()
		defer closeSession()
		pumpTerminalToWS(term, writer, logger)
	}()

	go func() {
		defer wg.Done()
		defer closeSession()
		pumpWSToTerminal(conn, term, pongTimeout, logger)
	}()

	if pingInterval > 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer closeSession()
			pumpWSPing(writer, pingInterval, pingStop, logger)
		}()
	}

	wg.Wait()
}

func pumpWSPing(writer *wsConnWriter, interval time.Duration, stop <-chan struct{}, logger Logger) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			if err := writer.writeMessage(websocket.PingMessage, nil); err != nil {
				if !errors.Is(err, net.ErrClosed) {
					logger.Printf("Write websocket ping failed: %v", err)
				}
				return
			}
		}
	}
}

func pumpTerminalToWS(term Terminal, writer *wsConnWriter, logger Logger) {
	buf := make([]byte, 4096)
	for {
		n, err := term.Read(buf)
		if n > 0 {
			if werr := writer.writeMessage(websocket.BinaryMessage, buf[:n]); werr != nil {
				logger.Printf("Write to websocket failed: %v", werr)
				return
			}
		}
		if err != nil {
			if !errors.Is(err, io.EOF) && !errors.Is(err, os.ErrClosed) {
				logger.Printf("Read from terminal failed: %v", err)
			}
			return
		}
	}
}

func pumpWSToTerminal(conn *websocket.Conn, term Terminal, pongTimeout time.Duration, logger Logger) {
	for {
		messageType, data, err := conn.ReadMessage()
		if err != nil {
			if websocket.IsUnexpectedCloseError(err, websocket.CloseNormalClosure, websocket.CloseGoingAway, websocket.CloseAbnormalClosure) {
				logger.Printf("Websocket closed unexpected: %v", err)
			}
			return
		}
		if pongTimeout > 0 {
			if err := conn.SetReadDeadline(time.Now().Add(pongTimeout)); err != nil {
				logger.Printf("Failed to refresh websocket read deadline: %v", err)
				return
			}
		}

		switch messageType {
		case websocket.BinaryMessage:
			if _, err := term.Write(data); err != nil {
				logger.Printf("Write to terminal failed: %v", err)
				return
			}
		case websocket.TextMessage:
			handleControlMessage(data, term, logger)
		}
	}
}

func handleControlMessage(data []byte, term Terminal, logger Logger) {
	var msg resizeMsg
	if err := json.Unmarshal(data, &msg); err != nil {
		return
	}
	if msg.Type != "resize" {
		return
	}
	if err := term.Resize(msg.Rows, msg.Cols); err != nil {
		logger.Printf("Resize terminal failed: %v", err)
	}
}

func isDistIndexPath(urlPath string) bool {
	sub := strings.TrimPrefix(urlPath, "/dist")
	return sub == "" || sub == "/" || sub == "/index.html"
}

// HandleDist for GET /dist/*filepath (Ghostty / xterm.js assets)
func (cfg Config) HandleDist(c *gin.Context) {
	if isDistIndexPath(c.Request.URL.Path) {
		if rendered, err := cfg.RenderIndexHTML(); err == nil {
			c.Data(http.StatusOK, "text/html; charset=utf-8", rendered)
			return
		}
	}
	dist := cfg.Dist
	if dist == nil {
		dist = frontend.GetFileSystem()
	}
	// Strip the "/dist" prefix for the file server
	staticServer := http.StripPrefix("/dist", http.FileServer(dist))
	staticServer.ServeHTTP(c.Writer, c.Request)
}

const defaultReadHeaderTimeout = 10 * time.Second

func newStandaloneServer(addr string, cfg Config) *http.Server {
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
	addr = cmp.Or(addr, ":8080")

	return &http.Server{
		Addr:              addr,
		Handler:           r,
		ReadHeaderTimeout: defaultReadHeaderTimeout,
	}
}

// Start initializes and runs the kittyd server.
// It handles POSIX signals:
// - SIGINT, SIGTERM: Graceful shutdown.
// - SIGHUP: Trigger OnReload callback.
func Start(addr string, cfg Config) error {
	cfg = getConfig(cfg)
	srv := newStandaloneServer(addr, cfg)

	// Service connections in a goroutine
	go func() {
		cfg.Logger.Printf("Listening on %s...", srv.Addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			cfg.Logger.Printf("listen: %s\n", err)
		}
	}()

	// Wait for interrupt signal to gracefully shutdown the server
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(quit)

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
			err := srv.Shutdown(ctx)
			cancel()
			if err != nil {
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
	var errs []error
	if t.ptmx != nil {
		if err := t.ptmx.Close(); err != nil && !errors.Is(err, os.ErrClosed) {
			errs = append(errs, err)
		}
	}
	if t.cmd != nil && t.cmd.Process != nil {
		if err := t.cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
			errs = append(errs, err)
		}
	}
	if t.cmd != nil {
		if err := t.cmd.Wait(); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (t *OSCommandTerminal) Resize(rows, cols int) error {
	if rows <= 0 || cols <= 0 || rows > math.MaxUint16 || cols > math.MaxUint16 {
		return fmt.Errorf("invalid terminal size: rows=%d, cols=%d", rows, cols)
	}
	return pty.Setsize(t.ptmx, &pty.Winsize{
		Rows: uint16(rows),
		Cols: uint16(cols),
	})
}
