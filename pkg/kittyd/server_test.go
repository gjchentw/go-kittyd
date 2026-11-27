package kittyd

import (
	"context"
	"errors"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type MockTerminal struct {
	io.ReadWriteCloser
	resized bool
}

func (m *MockTerminal) Resize(_, _ int) error {
	m.resized = true
	return nil
}

func (m *MockTerminal) Read(_ []byte) (int, error) {
	return 0, io.EOF
}

func (m *MockTerminal) Write(p []byte) (int, error) {
	return len(p), nil
}

func (m *MockTerminal) Close() error {
	return nil
}

func closeOSCommandTerminal(t *testing.T, term *OSCommandTerminal) {
	t.Helper()
	if err := term.Close(); err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) && !errors.Is(err, context.Canceled) {
			t.Errorf("unexpected error closing OSCommandTerminal: %v", err)
		}
	}
}

func TestSessionFactory(t *testing.T) {
	t.Parallel()

	factory := func() (Terminal, error) {
		return &MockTerminal{}, nil
	}

	term, err := factory()
	require.NoError(t, err)
	assert.NotNil(t, term)
}

func TestSessionFactoryError(t *testing.T) {
	t.Parallel()

	factory := func() (Terminal, error) {
		return nil, errors.New("fail")
	}

	term, err := factory()
	require.Error(t, err)
	assert.Nil(t, term)
}

func TestOSCommandTerminal(t *testing.T) {
	t.Parallel()

	cmd := exec.CommandContext(t.Context(), "sh", "-c", `printf 'TERM=%s\n' "$TERM"; IFS= read -r line; printf 'GOT=%s\n' "$line"`)
	term, err := NewOSCommandTerminal(cmd)
	require.NoError(t, err)
	defer closeOSCommandTerminal(t, term)

	require.NoError(t, term.Resize(24, 80))

	n, err := term.Write([]byte("hello-pty\n"))
	require.NoError(t, err)
	assert.Equal(t, len("hello-pty\n"), n)

	var out strings.Builder
	buf := make([]byte, 256)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		rn, rerr := term.Read(buf)
		if rn > 0 {
			out.Write(buf[:rn])
			if strings.Contains(out.String(), "GOT=hello-pty") {
				break
			}
		}
		if rerr != nil {
			break
		}
	}

	assert.Contains(t, out.String(), "TERM=xterm-kitty")
	assert.Contains(t, out.String(), "GOT=hello-pty")
}

func TestOSCommandTerminal_ResizeInvalidBounds(t *testing.T) {
	t.Parallel()

	cmd := exec.CommandContext(t.Context(), "cat")
	term, err := NewOSCommandTerminal(cmd)
	require.NoError(t, err)
	t.Cleanup(func() {
		closeOSCommandTerminal(t, term)
	})

	tests := []struct {
		name string
		rows int
		cols int
	}{
		{name: "zero rows", rows: 0, cols: 80},
		{name: "zero cols", rows: 24, cols: 0},
		{name: "negative rows", rows: -1, cols: 80},
		{name: "negative cols", rows: 24, cols: -10},
		{name: "rows overflow uint16", rows: math.MaxUint16 + 1, cols: 80},
		{name: "cols overflow uint16", rows: 24, cols: math.MaxUint16 + 1},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := term.Resize(tc.rows, tc.cols)
			require.Error(t, err)
		})
	}
}

func TestOSCommandTerminal_StartError(t *testing.T) {
	t.Parallel()

	cmd := exec.CommandContext(t.Context(), "/nonexistent-binary-for-kittyd-test")
	term, err := NewOSCommandTerminal(cmd)
	require.Error(t, err)
	assert.Nil(t, term)
}

func TestHandleWebsocket_Error(t *testing.T) {
	t.Parallel()

	cfg := Config{
		SessionFactory: func() (Terminal, error) {
			return nil, errors.New("factory failed")
		},
	}

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/ws", http.NoBody)

	assert.NotPanics(t, func() {
		getConfig(cfg).HandleWebsocket(c)
	})
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandleDist(t *testing.T) {
	t.Parallel()

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/dist/", http.NoBody)

	getConfig(Config{}).HandleDist(c)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "<html")
}

func TestNewStandaloneServer(t *testing.T) {
	t.Parallel()

	srv := newStandaloneServer("", Config{})
	assert.Equal(t, ":8080", srv.Addr)
	assert.Equal(t, defaultReadHeaderTimeout, srv.ReadHeaderTimeout)

	// Verify "/" redirects to "/dist/" with 301 Moved Permanently.
	w := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
	srv.Handler.ServeHTTP(w, req)
	assert.Equal(t, http.StatusMovedPermanently, w.Code)
	assert.Equal(t, "/dist/", w.Header().Get("Location"))

	// Verify custom addr is preserved.
	customSrv := newStandaloneServer(":9090", Config{})
	assert.Equal(t, ":9090", customSrv.Addr)
}

func TestStartSignals(t *testing.T) {
	reloadCalled := make(chan bool, 1)
	cfg := Config{
		SessionFactory: func() (Terminal, error) {
			return &MockTerminal{}, nil
		},
		OnReload: func() {
			reloadCalled <- true
		},
	}

	errChan := make(chan error, 1)
	go func() {
		errChan <- Start(":0", cfg)
	}()

	time.Sleep(200 * time.Millisecond)

	p, err := os.FindProcess(os.Getpid())
	require.NoError(t, err)
	require.NoError(t, p.Signal(syscall.SIGHUP))

	select {
	case <-reloadCalled:
	case <-time.After(1 * time.Second):
		t.Fatal("SIGHUP did not trigger OnReload")
	}

	require.NoError(t, p.Signal(syscall.SIGTERM))

	select {
	case err := <-errChan:
		require.NoError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("SIGTERM did not shut down the server within timeout")
	}
}
