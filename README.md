# kittyd

**kittyd** is a "ready-to-use" full-stack terminal access package. It is designed to provide a high-performance, modern Web Terminal solution for Go applications.

It integrates the powerful **Ghostty WASM** as the frontend interface, while the backend is built on **Go-Gin**, supporting WebSocket binary transmission and the Kitty Terminal Protocol (TERM=xterm-kitty). This ensures rich graphics and advanced key support.

> **Latest Update**: The default demo is now an **Echo Server** implementation, demonstrating the ability to handle non-blocking, byte-perfect terminal sessions without spawning an OS shell.

## ✨ Features

- **Full-Stack Integration**: Built-in Ghostty WASM frontend, bundled via Go `embed`, allowing deployment as a single binary.
- **High-Performance Backend**: Uses Go-Gin and gorilla/websocket to handle concurrent connections efficiently.
- **Kitty Protocol Support**: Defaults to `TERM=xterm-kitty`, supporting graphics and modern terminal features.
- **Byte-Perfect**: Uses Binary WebSocket transmission to ensure PTY data is transmitted accurately using `Uint8Array`.
- **Flexible Session API**: Uses `SessionFactory` and `Terminal` interface, allowing developers to implement custom terminal logic (e.g., SSH bridge, Serial port, or AI Agent CLI) without relying on `exec.Command`.
- **Signal Handling**: Supports graceful shutdown (`SIGTERM`, `SIGINT`) and configuration reload (`SIGHUP`).

## 🛠️ Build Instructions

Since the project includes frontend assets, you need to build the frontend first before compiling the Go binary.

### Prerequisites

- Go 1.21+
- Node.js & npm (for building the frontend)

### 1. Build Frontend Assets

The frontend code is located in the `frontend/` directory, built using Vite and `ghostty-web`.

```bash
cd frontend
npm install
npm run build
```

Upon success, a `frontend/dist/` directory will be generated containing `index.html`, `js`, `wasm`, and other files.

> **Note**: If `ghostty-web` is not available in the public registry, verify the package source or use the provided mock layout.

### 2. Compile Go Backend

Return to the project root directory, resolve dependencies, and compile:

```bash
cd ..
go mod tidy
go build -o demo ./cmd/demo
```

### 3. Run Demo (Echo Server)

```bash
./demo
```

Once started, visit `http://localhost:8080`.
The demo runs as an **Echo Service**. Any character you type will be immediately sent to the server and echoed back to the terminal.

- **Reload Config**: `kill -HUP <PID>` triggers the `OnReload` callback.
- **Graceful Shutdown**: `Ctrl+C` or `kill <PID>` safely shuts down the server.

## 📦 Usage

You can import `kittyd` as a package into your Go project. You need to implement the `Terminal` interface:

```go
type Terminal interface {
    io.ReadWriteCloser
    Resize(rows, cols int) error
}
```

Example usage:

```go
package main

import (
	"log"
	"github.com/gjchentw/go-kittyd/pkg/kittyd"
)

func main() {
	// Configure kittyd
	cfg := kittyd.Config{
		Address: "0.0.0.0:8080",

		// Define how to create a new session
		SessionFactory: func() (kittyd.Terminal, error) {
			// Return your Terminal implementation (e.g., specific Shell or Logic)
			return NewMyCustomTerminal(), nil
		},

        // Optional: Handle SIGHUP
        OnReload: func() {
            log.Println("Reloading config...")
        },
	}

	log.Println("Starting terminal server on :8080")
	if err := kittyd.Start(cfg); err != nil {
		log.Fatalf("Server failed: %v", err)
	}
}
```

## 📂 Project Structure

- `pkg/kittyd/`: Core logic (Server, WebSocket Handler, interfaces).
- `frontend/`: Frontend source code (Vite + Ghostty-Web).
  - `src/main.ts`: TypeScript source (WebSocket connection, Binary encoding, Resize logic).
  - `dist/`: Built static assets (embedded by Go).
- `cmd/demo/`: Example application (Echo Terminal implementation).

## License

MIT License
