# kittyd

**kittyd** is a "ready-to-use" full-stack terminal access package. It is designed to provide a high-performance, modern Web Terminal solution for Go applications.

It integrates the powerful **Ghostty WASM** as the frontend interface, while the backend is built on **Go-Gin** and **creack/pty**, supporting WebSocket binary transmission and the Kitty Terminal Protocol (TERM=xterm-kitty). This ensures rich graphics and advanced key support.

## ✨ Features

- **Full-Stack Integration**: Built-in Ghostty WASM frontend, bundled via Go `embed`, allowing deployment as a single binary.
- **High-Performance Backend**: Uses Go-Gin and gorilla/websocket to handle concurrent connections efficiently.
- **Kitty Protocol Support**: Defaults to `TERM=xterm-kitty`, supporting graphics and modern terminal features.
- **Byte-Perfect**: Uses Binary WebSocket transmission to ensure PTY data is transmitted accurately without corruption.
- **Handler Pattern**: Through the `CommandFactory` interface, developers can customize the command to run (e.g., a specific Shell or an AI Agent CLI).
- **Auto-Resize**: Supports synchronizing frontend window resize events to the backend PTY.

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

> **Note**: If you are not familiar with npm, please ensure that the `frontend/dist/ghostty-vt.wasm` file exists, otherwise the browser cannot load the terminal core.

### 2. Compile Go Backend

Return to the project root directory, resolve dependencies, and compile:

```bash
cd ..
go mod tidy
go build -o demo ./cmd/demo
```

### 3. Run Demo

```bash
./demo
```

Once started, visit `http://localhost:8080` in your browser to use the terminal.

## 📦 Usage

You can import `kittyd` as a package into your Go project:

```go
package main

import (
	"log"
	"os/exec"
	"kittyd/pkg/kittyd" // Please replace with your actual module path
)

func main() {
	// Configure kittyd
	cfg := kittyd.Config{
		Address: "0.0.0.0:8080",

		// Define the command to start upon connection
		CommandFactory: func() *exec.Cmd {
			// e.g., start zsh, or your AI Agent CLI
			return exec.Command("/bin/zsh")
		},
	}

	log.Println("Starting terminal server on :8080")
	if err := kittyd.Start(cfg); err != nil {
		log.Fatalf("Server failed: %v", err)
	}
}
```

## 📂 Project Structure

- `pkg/kittyd/`: Core logic (Server, WebSocket Handler, PTY Management).
- `frontend/`: Frontend source code (Vite + Ghostty-Web).
  - `src/`: TypeScript source (WebSocket connection and Resize logic).
  - `dist/`: Built static assets (embedded by Go).
- `cmd/demo/`: Example application.

## License

MIT License
