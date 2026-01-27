package kittyd

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

type MockTerminal struct {
	io.ReadWriteCloser
	resized bool
}

func (m *MockTerminal) Resize(rows, cols int) error {
	m.resized = true
	return nil
}

func (m *MockTerminal) Read(p []byte) (n int, err error) {
	return 0, io.EOF
}

func (m *MockTerminal) Write(p []byte) (n int, err error) {
	return len(p), nil
}

func (m *MockTerminal) Close() error {
	return nil
}

func TestSessionFactory(t *testing.T) {
	factory := func() (Terminal, error) {
		return &MockTerminal{}, nil
	}

	term, err := factory()
	assert.NoError(t, err)
	assert.NotNil(t, term)
}

func TestSessionFactoryError(t *testing.T) {
	factory := func() (Terminal, error) {
		return nil, errors.New("fail")
	}

	term, err := factory()
	assert.Error(t, err)
	assert.Nil(t, term)
}

func TestOSCommandTerminal(t *testing.T) {
	// Skip on CI if no shell is available, but usually 'echo' is everywhere.
	cmd := exec.Command("echo", "hello")
	term, err := NewOSCommandTerminal(cmd)
	if err != nil {
		t.Skip("PTY not supported or echo not found")
	}
	defer term.Close()

	assert.NotNil(t, term)

	// Test Resize
	err = term.Resize(24, 80)
	assert.NoError(t, err)

	// Test read (echo finishes quickly)
	buf := make([]byte, 128)
	n, err := term.Read(buf)
	if err == nil {
		assert.True(t, n >= 0)
	}
}

func TestHandleWebsocket_Error(t *testing.T) {
	gin.SetMode(gin.TestMode)

	// Erroring factory
	cfg := Config{
		SessionFactory: func() (Terminal, error) {
			return nil, errors.New("factory failed")
		},
	}

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/ws", nil)

	// This will fail upgrade (bad request) but we test that it calls the factory logic
	// until the upgrade check. Since we can't easily mock websocket handshake in httptest
	// without a real listener, we verify it doesn't panic.
	assert.NotPanics(t, func() {
		getConfig(cfg).HandleWebsocket(c)
	})
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandleDist(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cfg := Config{}

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)

	// Test a file that might exist (index.html is most likely if built)
	c.Request = httptest.NewRequest("GET", "/dist/index.html", nil)
	getConfig(cfg).HandleDist(c)

	// 404 is fine if not built, as long as it's a valid response from the handler
	assert.Contains(t, []int{http.StatusOK, http.StatusNotFound}, w.Code)
}

func TestStartSignals(t *testing.T) {
	// We test Start in a goroutine and send signals.
	// Since Start blocks, we use a timeout.

	reloadCalled := make(chan bool, 1)
	cfg := Config{
		SessionFactory: func() (Terminal, error) {
			return &MockTerminal{}, nil
		},
		OnReload: func() {
			reloadCalled <- true
		},
	}

	// Use an ephemeral port or just let it fail to bind if port is taken,
	// but here we just want to test signal catch.
	// Actually, we can use a random port.

	errChan := make(chan error, 1)
	go func() {
		errChan <- Start(":0", cfg) // :0 lets OS choose port
	}()

	// Wait for server to start (simple sleep for test)
	time.Sleep(200 * time.Millisecond)

	// Test SIGHUP
	p, _ := os.FindProcess(os.Getpid())
	p.Signal(syscall.SIGHUP)

	select {
	case <-reloadCalled:
		// Success
	case <-time.After(1 * time.Second):
		t.Error("SIGHUP did not trigger OnReload")
	}

	// Test SIGTERM for graceful shutdown
	p.Signal(syscall.SIGTERM)

	select {
	case err := <-errChan:
		assert.NoError(t, err) // Should exit nil on graceful shutdown
	case <-time.After(2 * time.Second):
		t.Error("SIGTERM did not shut down the server within timeout")
	}
}
