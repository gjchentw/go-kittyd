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
	"github.com/gorilla/websocket"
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

func TestHandleWebsocketSubprotocols(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		serverProtos []string
		clientProtos []string
		mutateAfter  bool
		wantProto    string
	}{
		{
			name:         "matches telnet subprotocol",
			serverProtos: []string{"telnet"},
			clientProtos: []string{"telnet"},
			wantProto:    "telnet",
		},
		{
			name:         "matches telnet in client multi-value list",
			serverProtos: []string{"telnet"},
			clientProtos: []string{"binary", "telnet"},
			wantProto:    "telnet",
		},
		{
			name:         "omits header when server subprotocols nil",
			serverProtos: nil,
			clientProtos: []string{"telnet"},
			wantProto:    "",
		},
		{
			name:         "omits header when server subprotocols empty",
			serverProtos: []string{},
			clientProtos: []string{"telnet"},
			wantProto:    "",
		},
		{
			name:         "omits header when client sends unmatched subprotocol",
			serverProtos: []string{"telnet"},
			clientProtos: []string{"ssh"},
			wantProto:    "",
		},
		{
			name:         "omits header when client sends no subprotocol",
			serverProtos: []string{"telnet"},
			clientProtos: nil,
			wantProto:    "",
		},
		{
			name:         "defensively copies server subprotocols slice",
			serverProtos: []string{"telnet"},
			clientProtos: []string{"telnet"},
			mutateAfter:  true,
			wantProto:    "telnet",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			gin.SetMode(gin.TestMode)
			engine := gin.New()
			cfg := Config{
				SessionFactory: func() (Terminal, error) {
					return NewEchoTerminal(), nil
				},
				Subprotocols: tc.serverProtos,
				PingInterval: -1,
			}
			k := New(cfg)
			if tc.mutateAfter && len(cfg.Subprotocols) > 0 {
				cfg.Subprotocols[0] = "mutated"
			}
			engine.GET("/ws", k.WS)

			srv := httptest.NewServer(engine)
			t.Cleanup(srv.Close)

			wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"
			dialer := websocket.Dialer{
				Subprotocols: tc.clientProtos,
			}
			conn, resp, err := dialer.DialContext(t.Context(), wsURL, nil)
			require.NoError(t, err)
			if resp != nil && resp.Body != nil {
				t.Cleanup(func() { _ = resp.Body.Close() })
			}
			t.Cleanup(func() { _ = conn.Close() })

			assert.Equal(t, http.StatusSwitchingProtocols, resp.StatusCode)
			assert.Equal(t, tc.wantProto, resp.Header.Get("Sec-WebSocket-Protocol"))

			// Confirm bidirectional terminal I/O still works after negotiation.
			require.NoError(t, conn.WriteMessage(websocket.BinaryMessage, []byte("hi")))
			msgType, payload, err := conn.ReadMessage()
			require.NoError(t, err)
			assert.Equal(t, websocket.BinaryMessage, msgType)
			assert.Equal(t, []byte("hi"), payload)
		})
	}
}

func TestHandleWebsocketSessionFactoryWithInfo(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name             string
		clientProtos     []string
		useInfoFactory   bool
		useLegacyFactory bool
		factoryErr       error
		directHandler    bool
		wantInfoCalled   bool
		wantLegacyCalled bool
		wantSubprotocol  string
		wantTextErrSub   string
		wantClose        bool
	}{
		{
			name:            "passes negotiated telnet subprotocol to SessionFactoryWithInfo",
			clientProtos:    []string{"telnet"},
			useInfoFactory:  true,
			wantInfoCalled:  true,
			wantSubprotocol: "telnet",
		},
		{
			name:            "passes empty subprotocol when client sends none",
			clientProtos:    nil,
			useInfoFactory:  true,
			wantInfoCalled:  true,
			wantSubprotocol: "",
		},
		{
			name:             "prefers SessionFactoryWithInfo over legacy SessionFactory",
			clientProtos:     []string{"telnet"},
			useInfoFactory:   true,
			useLegacyFactory: true,
			wantInfoCalled:   true,
			wantLegacyCalled: false,
			wantSubprotocol:  "telnet",
		},
		{
			name:             "falls back to legacy SessionFactory when SessionFactoryWithInfo is nil",
			clientProtos:     []string{"telnet"},
			useInfoFactory:   false,
			useLegacyFactory: true,
			wantInfoCalled:   false,
			wantLegacyCalled: true,
		},
		{
			name:            "factory error reports text error and closes cleanly",
			clientProtos:    []string{"telnet"},
			useInfoFactory:  true,
			factoryErr:      errors.New("boom session"),
			wantInfoCalled:  true,
			wantSubprotocol: "telnet",
			wantTextErrSub:  "Failed to create terminal: boom session",
			wantClose:       true,
		},
		{
			name:          "both factories nil closes safely without panic",
			clientProtos:  []string{"telnet"},
			directHandler: true,
			wantClose:     true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var (
				infoCalled   bool
				legacyCalled bool
				gotInfo      SessionInfo
			)

			cfg := Config{
				Subprotocols: []string{"telnet"},
				PingInterval: -1,
			}
			if tc.useInfoFactory {
				cfg.SessionFactoryWithInfo = func(info SessionInfo) (Terminal, error) {
					infoCalled = true
					gotInfo = info
					if tc.factoryErr != nil {
						return nil, tc.factoryErr
					}
					return NewEchoTerminal(), nil
				}
			}
			if tc.useLegacyFactory {
				cfg.SessionFactory = func() (Terminal, error) {
					legacyCalled = true
					return NewEchoTerminal(), nil
				}
			}

			gin.SetMode(gin.TestMode)
			engine := gin.New()
			if tc.directHandler {
				engine.GET("/ws", cfg.HandleWebsocket)
			} else {
				k := New(cfg)
				engine.GET("/ws", k.WS)
			}

			srv := httptest.NewServer(engine)
			t.Cleanup(srv.Close)

			wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"
			dialer := websocket.Dialer{Subprotocols: tc.clientProtos}
			conn, resp, err := dialer.DialContext(t.Context(), wsURL, nil)
			require.NoError(t, err)
			if resp != nil && resp.Body != nil {
				t.Cleanup(func() { _ = resp.Body.Close() })
			}
			t.Cleanup(func() { _ = conn.Close() })

			if tc.wantClose {
				if tc.wantTextErrSub != "" {
					msgType, data, readErr := conn.ReadMessage()
					require.NoError(t, readErr)
					assert.Equal(t, websocket.TextMessage, msgType)
					assert.Contains(t, string(data), tc.wantTextErrSub)
				}
				_, _, closeErr := conn.ReadMessage()
				require.Error(t, closeErr)
			} else {
				require.NoError(t, conn.WriteMessage(websocket.BinaryMessage, []byte("ping")))
				msgType, data, readErr := conn.ReadMessage()
				require.NoError(t, readErr)
				assert.Equal(t, websocket.BinaryMessage, msgType)
				assert.Equal(t, []byte("ping"), data)
			}

			assert.Equal(t, tc.wantInfoCalled, infoCalled)
			assert.Equal(t, tc.wantLegacyCalled, legacyCalled)
			if tc.wantInfoCalled {
				assert.Equal(t, tc.wantSubprotocol, gotInfo.Subprotocol)
			}
		})
	}
}
