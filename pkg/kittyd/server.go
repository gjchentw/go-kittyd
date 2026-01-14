package kittyd

import (
	"encoding/json"
	"io"
	"kittyd/frontend"
	"log"
	"net/http"
	"os"
	"os/exec"
	"sync"
	"syscall"

	"unsafe"

	"github.com/creack/pty"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

// CommandFactory is a function that returns the command to be executed in the terminal.
type CommandFactory func() *exec.Cmd

type Config struct {
	Address        string
	CommandFactory CommandFactory
}

var upgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool {
		return true
	},
}

// Start initializes and runs the kittyd server.
func Start(cfg Config) error {
	r := gin.Default()

	// Serve the embedded frontend assets
	r.StaticFS("/assets", frontend.GetFileSystem())
	
	// Main entry point, redirect to assets/index.html if needed, or serve directly?
	// Ghostty WASM usually needs to be served.
	// Let's explicitly serve index.html at root for convenience
	r.GET("/", func(c *gin.Context) {
		c.FileFromFS("index.html", frontend.GetFileSystem())
	})

	r.GET("/ws", func(c *gin.Context) {
		handleWebsocket(c.Writer, c.Request, cfg.CommandFactory)
	})

	log.Printf("Listening on %s...", cfg.Address)
	return r.Run(cfg.Address)
}

type resizeMsg struct {
	Type string `json:"type"` // "resize"
	Rows int    `json:"rows"`
	Cols int    `json:"cols"`
}

func handleWebsocket(w http.ResponseWriter, r *http.Request, factory CommandFactory) {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("Failed to upgrade websocket: %v", err)
		return
	}
	defer conn.Close()

	cmd := factory()
	
	// Enforce TERM=xterm-kitty
	cmd.Env = append(os.Environ(), "TERM=xterm-kitty")

	// Start the command with a PTY
	ptmx, err := pty.Start(cmd)
	if err != nil {
		log.Printf("Failed to start pty: %v", err)
		conn.WriteMessage(websocket.TextMessage, []byte("Failed to start pty: "+err.Error()))
		return
	}
	defer func() {
		_ = ptmx.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()

	// Handle window resize logic
	// We need a way to set initial size or handle resize events from the client
	
	var wg sync.WaitGroup
	wg.Add(2)

	// PTY Reader -> Websocket Writer (Binary)
	go func() {
		defer wg.Done()
		buf := make([]byte, 4096)
		for {
			n, err := ptmx.Read(buf)
			if err != nil {
				if err != io.EOF {
					log.Printf("Read from pty failed: %v", err)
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

	// Websocket Reader -> PTY Writer (Binary) & Control (Text)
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
				// Byte-perfect pass-through to PTY
				_, err = ptmx.Write(data)
				if err != nil {
					log.Printf("Write to pty failed: %v", err)
					break
				}
			} else if messageType == websocket.TextMessage {
				// Control message (JSON)
				var msg resizeMsg
				if err := json.Unmarshal(data, &msg); err == nil {
					if msg.Type == "resize" {
						setWinsize(ptmx, msg.Rows, msg.Cols)
					}
				}
			}
		}
	}()

	wg.Wait()
}

// setWinsize uses syscall to set the terminal size
func setWinsize(f *os.File, rows, cols int) {
	ws := struct {
		Row uint16
		Col uint16
		X   uint16
		Y   uint16
	}{uint16(rows), uint16(cols), 0, 0}
	
	_, _, errno := syscall.Syscall(
		syscall.SYS_IOCTL,
		f.Fd(),
		syscall.TIOCSWINSZ,
		uintptr(unsafe.Pointer(&ws)),
	)
	if errno != 0 {
		log.Printf("Failed to set winsize: %v", errno)
	}
}
