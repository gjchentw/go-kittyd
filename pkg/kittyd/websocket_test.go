package kittyd_test

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/ginmills/ginmill"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gjchentw/go-kittyd/pkg/kittyd"
)

type testLogger struct {
	mu   sync.Mutex
	logs []string
}

func (l *testLogger) Printf(format string, v ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.logs = append(l.logs, fmt.Sprintf(format, v...))
}

func (l *testLogger) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Join(l.logs, "\n")
}

type resizeEvent struct {
	rows int
	cols int
}

// transformTerminal is an independent Terminal implementation used to verify
// backend-agnostic swapping, resize forwarding, and coordinated close behavior.
type transformTerminal struct {
	reader    *io.PipeReader
	writer    *io.PipeWriter
	transform func([]byte) []byte
	resizeCh  chan resizeEvent
	resizeErr error
	writeErr  error
	closed    atomic.Bool
	closeOnce sync.Once
}

func newTransformTerminal(transform func([]byte) []byte) *transformTerminal {
	r, w := io.Pipe()
	return &transformTerminal{
		reader:    r,
		writer:    w,
		transform: transform,
		resizeCh:  make(chan resizeEvent, 4),
	}
}

func (t *transformTerminal) Read(p []byte) (int, error) {
	return t.reader.Read(p)
}

func (t *transformTerminal) Write(p []byte) (int, error) {
	if t.writeErr != nil {
		return 0, t.writeErr
	}
	out := p
	if t.transform != nil {
		out = t.transform(p)
	}
	return t.writer.Write(out)
}

func (t *transformTerminal) Close() error {
	var err error
	t.closeOnce.Do(func() {
		t.closed.Store(true)
		err = t.writer.Close()
	})
	return err
}

func (t *transformTerminal) Resize(rows, cols int) error {
	t.resizeCh <- resizeEvent{rows: rows, cols: cols}
	return t.resizeErr
}

// eofTerminal outputs one chunk and then returns io.EOF.
type eofTerminal struct {
	payload []byte
	sent    bool
	closed  atomic.Bool
}

func (t *eofTerminal) Read(p []byte) (int, error) {
	if !t.sent {
		t.sent = true
		n := copy(p, t.payload)
		return n, nil
	}
	return 0, io.EOF
}

func (t *eofTerminal) Write(p []byte) (int, error) {
	return len(p), nil
}

func (t *eofTerminal) Close() error {
	t.closed.Store(true)
	return nil
}

func (t *eofTerminal) Resize(_, _ int) error {
	return nil
}

func startWSServer(t *testing.T, cfg kittyd.Config) (wsURL string, handlerDone <-chan struct{}) {
	t.Helper()

	doneCh := make(chan struct{}, 8)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Next()
		if c.Request.URL.Path == "/ws" {
			doneCh <- struct{}{}
		}
	})

	s := &ginmill.Server{Engine: r}
	s.With(kittyd.Features(kittyd.New(cfg)))

	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)

	return "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws", doneCh
}

func dialWS(t *testing.T, wsURL string) *websocket.Conn {
	t.Helper()

	conn, resp, err := websocket.DefaultDialer.DialContext(t.Context(), wsURL, nil)
	require.NoError(t, err)
	if resp != nil && resp.Body != nil {
		require.NoError(t, resp.Body.Close())
	}
	t.Cleanup(func() {
		if cerr := conn.Close(); cerr != nil && !errors.Is(cerr, net.ErrClosed) {
			t.Logf("close websocket cleanup: %v", cerr)
		}
	})
	return conn
}

func waitDone(t *testing.T, ch <-chan struct{}, msg string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting: %s", msg)
	}
}

func TestWebSocket_EchoRoundTripAndClientCloseTeardown(t *testing.T) {
	t.Parallel()

	logger := &testLogger{}
	wsURL, handlerDone := startWSServer(t, kittyd.Config{
		Logger: logger, // SessionFactory nil -> defaults to EchoTerminal
	})

	conn := dialWS(t, wsURL)
	require.NoError(t, conn.WriteMessage(websocket.BinaryMessage, []byte("hello kittyd")))

	msgType, data, err := conn.ReadMessage()
	require.NoError(t, err)
	assert.Equal(t, websocket.BinaryMessage, msgType)
	assert.Equal(t, []byte("hello kittyd"), data)

	require.NoError(t, conn.Close())
	waitDone(t, handlerDone, "HandleWebsocket should return promptly after client closes connection")
}

func TestWebSocket_BackendAgnosticSwapAndSessionIsolation(t *testing.T) {
	t.Parallel()

	var sessionSeq atomic.Int32
	wsURL, handlerDone := startWSServer(t, kittyd.Config{
		Logger: &testLogger{},
		SessionFactory: func() (kittyd.Terminal, error) {
			id := sessionSeq.Add(1)
			return newTransformTerminal(func(in []byte) []byte {
				return fmt.Appendf(nil, "S%d:%s", id, bytes.ToUpper(in))
			}), nil
		},
	})

	conn1 := dialWS(t, wsURL)
	conn2 := dialWS(t, wsURL)

	require.NoError(t, conn1.WriteMessage(websocket.BinaryMessage, []byte("alpha")))
	require.NoError(t, conn2.WriteMessage(websocket.BinaryMessage, []byte("beta")))

	_, data1, err := conn1.ReadMessage()
	require.NoError(t, err)
	assert.Equal(t, []byte("S1:ALPHA"), data1)

	_, data2, err := conn2.ReadMessage()
	require.NoError(t, err)
	assert.Equal(t, []byte("S2:BETA"), data2)
	assert.Equal(t, int32(2), sessionSeq.Load())

	require.NoError(t, conn1.Close())
	require.NoError(t, conn2.Close())
	waitDone(t, handlerDone, "first session should exit cleanly")
	waitDone(t, handlerDone, "second session should exit cleanly")
}

func TestWebSocket_ResizeAndIgnoredTextControlMessages(t *testing.T) {
	t.Parallel()

	term := newTransformTerminal(nil)
	logger := &testLogger{}
	wsURL, handlerDone := startWSServer(t, kittyd.Config{
		Logger: logger,
		SessionFactory: func() (kittyd.Terminal, error) {
			return term, nil
		},
	})

	conn := dialWS(t, wsURL)

	// Valid resize control message.
	require.NoError(t, conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"resize","rows":30,"cols":100}`)))
	select {
	case ev := <-term.resizeCh:
		assert.Equal(t, resizeEvent{rows: 30, cols: 100}, ev)
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for Resize call")
	}

	// Malformed JSON and unknown control type must be ignored without closing or writing.
	require.NoError(t, conn.WriteMessage(websocket.TextMessage, []byte(`{bad-json`)))
	require.NoError(t, conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"ping"}`)))

	// Binary stream must still work and must not contain any of the text messages.
	require.NoError(t, conn.WriteMessage(websocket.BinaryMessage, []byte("still-alive")))
	msgType, data, err := conn.ReadMessage()
	require.NoError(t, err)
	assert.Equal(t, websocket.BinaryMessage, msgType)
	assert.Equal(t, []byte("still-alive"), data)
	assert.Empty(t, term.resizeCh)

	require.NoError(t, conn.Close())
	waitDone(t, handlerDone, "session should close cleanly after client disconnect")
	assert.True(t, term.closed.Load())
}

func TestWebSocket_ResizeErrorIsLoggedWithoutBreakingSession(t *testing.T) {
	t.Parallel()

	term := newTransformTerminal(nil)
	term.resizeErr = errors.New("resize rejected")
	logger := &testLogger{}
	wsURL, handlerDone := startWSServer(t, kittyd.Config{
		Logger: logger,
		SessionFactory: func() (kittyd.Terminal, error) {
			return term, nil
		},
	})

	conn := dialWS(t, wsURL)
	require.NoError(t, conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"resize","rows":0,"cols":0}`)))
	select {
	case <-term.resizeCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for Resize error path")
	}

	// Session remains operational after a resize error.
	require.NoError(t, conn.WriteMessage(websocket.BinaryMessage, []byte("ok")))
	_, data, err := conn.ReadMessage()
	require.NoError(t, err)
	assert.Equal(t, []byte("ok"), data)

	require.NoError(t, conn.Close())
	waitDone(t, handlerDone, "session should exit cleanly")
	assert.Contains(t, logger.String(), "resize rejected")
}

func TestWebSocket_SessionFactoryError(t *testing.T) {
	t.Parallel()

	logger := &testLogger{}
	wsURL, handlerDone := startWSServer(t, kittyd.Config{
		Logger: logger,
		SessionFactory: func() (kittyd.Terminal, error) {
			return nil, errors.New("backend unavailable")
		},
	})

	conn := dialWS(t, wsURL)
	msgType, data, err := conn.ReadMessage()
	require.NoError(t, err)
	assert.Equal(t, websocket.TextMessage, msgType)
	assert.Contains(t, string(data), "backend unavailable")

	// Next read should observe server-side close.
	_, _, err = conn.ReadMessage()
	require.Error(t, err)
	waitDone(t, handlerDone, "handler should return after factory error")
	assert.Contains(t, logger.String(), "backend unavailable")
}

func TestWebSocket_NilSessionFactoryDirectConfig(t *testing.T) {
	t.Parallel()

	handlerDone := make(chan struct{}, 1)
	r := gin.New()
	cfg := kittyd.Config{} // Both SessionFactory and Logger intentionally nil.
	r.GET("/ws", func(c *gin.Context) {
		defer func() { handlerDone <- struct{}{} }()
		cfg.HandleWebsocket(c)
	})

	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"
	conn := dialWS(t, wsURL)
	_, _, err := conn.ReadMessage()
	require.Error(t, err)
	waitDone(t, handlerDone, "handler with nil SessionFactory should exit cleanly")
}

func TestWebSocket_TerminalEOFClosesConnection(t *testing.T) {
	t.Parallel()

	term := &eofTerminal{payload: []byte("goodbye")}
	wsURL, handlerDone := startWSServer(t, kittyd.Config{
		Logger: &testLogger{},
		SessionFactory: func() (kittyd.Terminal, error) {
			return term, nil
		},
	})

	conn := dialWS(t, wsURL)
	msgType, data, err := conn.ReadMessage()
	require.NoError(t, err)
	assert.Equal(t, websocket.BinaryMessage, msgType)
	assert.Equal(t, []byte("goodbye"), data)

	// Client does NOT close; server must close the WS once terminal hits io.EOF.
	_, _, err = conn.ReadMessage()
	require.Error(t, err)
	waitDone(t, handlerDone, "handler should return promptly after terminal EOF")
	assert.True(t, term.closed.Load())
}

func TestWebSocket_TerminalWriteErrorTeardown(t *testing.T) {
	t.Parallel()

	term := newTransformTerminal(nil)
	term.writeErr = errors.New("write broken")
	logger := &testLogger{}
	wsURL, handlerDone := startWSServer(t, kittyd.Config{
		Logger: logger,
		SessionFactory: func() (kittyd.Terminal, error) {
			return term, nil
		},
	})

	conn := dialWS(t, wsURL)
	require.NoError(t, conn.WriteMessage(websocket.BinaryMessage, []byte("trigger-error")))

	_, _, err := conn.ReadMessage()
	require.Error(t, err)
	waitDone(t, handlerDone, "handler should exit promptly on terminal write failure")
	assert.True(t, term.closed.Load())
	assert.Contains(t, logger.String(), "write broken")
}

func TestWebSocket_NonUpgradeRequestRejected(t *testing.T) {
	t.Parallel()

	r := gin.New()
	s := &ginmill.Server{Engine: r}
	s.With(kittyd.Features(kittyd.New(kittyd.Config{Logger: &testLogger{}})))

	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+"/ws", http.NoBody)
	require.NoError(t, err)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() {
		assert.NoError(t, resp.Body.Close())
	}()

	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
}

func TestGinmillCoexistenceAndZeroConfigDefaults(t *testing.T) {
	t.Parallel()

	r := gin.New()
	r.GET("/healthz", func(c *gin.Context) {
		c.String(http.StatusOK, "healthy")
	})

	// Mount kittyd with zero-value Config alongside application routes.
	s := &ginmill.Server{Engine: r}
	s.With(kittyd.Features(kittyd.New(kittyd.Config{})))

	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)

	// 1. Existing app route remains unaffected.
	healthReq, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+"/healthz", http.NoBody)
	require.NoError(t, err)
	healthResp, err := http.DefaultClient.Do(healthReq)
	require.NoError(t, err)
	healthBody, err := io.ReadAll(healthResp.Body)
	require.NoError(t, healthResp.Body.Close())
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, healthResp.StatusCode)
	assert.Equal(t, "healthy", string(healthBody))

	// 2. Default embedded frontend asset is served at /dist/.
	distReq, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+"/dist/", http.NoBody)
	require.NoError(t, err)
	distResp, err := http.DefaultClient.Do(distReq)
	require.NoError(t, err)
	distBody, err := io.ReadAll(distResp.Body)
	require.NoError(t, distResp.Body.Close())
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, distResp.StatusCode)
	assert.Contains(t, string(distBody), "<html")

	// 3. Default EchoTerminal works over /ws.
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"
	conn := dialWS(t, wsURL)
	require.NoError(t, conn.WriteMessage(websocket.BinaryMessage, []byte("coexist")))
	_, data, err := conn.ReadMessage()
	require.NoError(t, err)
	assert.Equal(t, []byte("coexist"), data)
}

func TestCustomDistFileSystemOverride(t *testing.T) {
	t.Parallel()

	customFS := fstest.MapFS{
		"custom.txt": &fstest.MapFile{Data: []byte("custom-frontend-asset")},
	}

	r := gin.New()
	s := &ginmill.Server{Engine: r}
	s.With(kittyd.Features(kittyd.New(kittyd.Config{
		Dist:   http.FS(customFS),
		Logger: &testLogger{},
	})))

	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+"/dist/custom.txt", http.NoBody)
	require.NoError(t, err)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, resp.Body.Close())
	require.NoError(t, err)

	assert.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, "custom-frontend-asset", string(body))
}

func TestWebSocket_DefaultSameOriginProtection(t *testing.T) {
	t.Parallel()

	var factoryCalls atomic.Int32
	wsURL, handlerDone := startWSServer(t, kittyd.Config{
		Logger: &testLogger{},
		SessionFactory: func() (kittyd.Terminal, error) {
			factoryCalls.Add(1)
			return kittyd.NewEchoTerminal(), nil
		},
	})

	// 1. Missing Origin header (non-browser client) is allowed.
	connNoOrigin := dialWS(t, wsURL)
	require.NoError(t, connNoOrigin.WriteMessage(websocket.BinaryMessage, []byte("no-origin")))
	_, data, err := connNoOrigin.ReadMessage()
	require.NoError(t, err)
	assert.Equal(t, []byte("no-origin"), data)
	require.NoError(t, connNoOrigin.Close())
	waitDone(t, handlerDone, "no-origin session should exit cleanly")
	assert.Equal(t, int32(1), factoryCalls.Load())

	// 2. Same-origin header is allowed.
	sameOrigin := "http" + strings.TrimPrefix(strings.TrimSuffix(wsURL, "/ws"), "ws")
	sameHeader := http.Header{"Origin": []string{sameOrigin}}
	connSame, respSame, err := websocket.DefaultDialer.DialContext(t.Context(), wsURL, sameHeader)
	require.NoError(t, err)
	if respSame != nil && respSame.Body != nil {
		require.NoError(t, respSame.Body.Close())
	}
	require.NoError(t, connSame.WriteMessage(websocket.BinaryMessage, []byte("same-origin")))
	_, data, err = connSame.ReadMessage()
	require.NoError(t, err)
	assert.Equal(t, []byte("same-origin"), data)
	require.NoError(t, connSame.Close())
	waitDone(t, handlerDone, "same-origin session should exit cleanly")
	assert.Equal(t, int32(2), factoryCalls.Load())

	// 3. Cross-origin header is rejected with 403 Forbidden and never calls SessionFactory.
	crossHeader := http.Header{"Origin": []string{"https://evil.example"}}
	connCross, respCross, err := websocket.DefaultDialer.DialContext(t.Context(), wsURL, crossHeader)
	if connCross != nil {
		if cerr := connCross.Close(); cerr != nil && !errors.Is(cerr, net.ErrClosed) {
			t.Logf("close unexpected cross-origin conn: %v", cerr)
		}
	}
	require.Error(t, err)
	require.NotNil(t, respCross)
	if respCross.Body != nil {
		require.NoError(t, respCross.Body.Close())
	}
	assert.Equal(t, http.StatusForbidden, respCross.StatusCode)
	waitDone(t, handlerDone, "rejected cross-origin handler should return immediately")
	assert.Equal(t, int32(2), factoryCalls.Load())
}

func TestWebSocket_CustomCheckOrigin(t *testing.T) {
	t.Parallel()

	var factoryCalls atomic.Int32
	wsURL, handlerDone := startWSServer(t, kittyd.Config{
		Logger: &testLogger{},
		SessionFactory: func() (kittyd.Terminal, error) {
			factoryCalls.Add(1)
			return kittyd.NewEchoTerminal(), nil
		},
		CheckOrigin: func(r *http.Request) bool {
			return r.Header.Get("Origin") == "https://app.example"
		},
	})

	// 1. Allowlisted origin succeeds.
	allowedHeader := http.Header{"Origin": []string{"https://app.example"}}
	connAllowed, respAllowed, err := websocket.DefaultDialer.DialContext(t.Context(), wsURL, allowedHeader)
	require.NoError(t, err)
	if respAllowed != nil && respAllowed.Body != nil {
		require.NoError(t, respAllowed.Body.Close())
	}
	require.NoError(t, connAllowed.WriteMessage(websocket.BinaryMessage, []byte("allowed")))
	_, data, err := connAllowed.ReadMessage()
	require.NoError(t, err)
	assert.Equal(t, []byte("allowed"), data)
	require.NoError(t, connAllowed.Close())
	waitDone(t, handlerDone, "allowlisted origin session should exit cleanly")
	assert.Equal(t, int32(1), factoryCalls.Load())

	// 2. Non-allowlisted origin (even same-origin) is rejected with 403 Forbidden.
	deniedHeader := http.Header{"Origin": []string{"https://other.example"}}
	connDenied, respDenied, err := websocket.DefaultDialer.DialContext(t.Context(), wsURL, deniedHeader)
	if connDenied != nil {
		if cerr := connDenied.Close(); cerr != nil && !errors.Is(cerr, net.ErrClosed) {
			t.Logf("close unexpected denied conn: %v", cerr)
		}
	}
	require.Error(t, err)
	require.NotNil(t, respDenied)
	if respDenied.Body != nil {
		require.NoError(t, respDenied.Body.Close())
	}
	assert.Equal(t, http.StatusForbidden, respDenied.StatusCode)
	waitDone(t, handlerDone, "denied origin handler should return immediately")
	assert.Equal(t, int32(1), factoryCalls.Load())
}

func TestWebSocket_KeepAlive_PongExtendsIdleSession(t *testing.T) {
	t.Parallel()

	wsURL, handlerDone := startWSServer(t, kittyd.Config{
		Logger:         &testLogger{},
		SessionFactory: func() (kittyd.Terminal, error) { return kittyd.NewEchoTerminal(), nil },
		PingInterval:   40 * time.Millisecond,
		PongTimeout:    140 * time.Millisecond,
		WriteTimeout:   500 * time.Millisecond,
	})

	conn := dialWS(t, wsURL)
	var pings atomic.Int32
	defaultPing := conn.PingHandler()
	conn.SetPingHandler(func(appData string) error {
		pings.Add(1)
		return defaultPing(appData)
	})

	readCh := make(chan []byte, 4)
	readErrCh := make(chan error, 1)
	go func() {
		for {
			_, data, err := conn.ReadMessage()
			if err != nil {
				readErrCh <- err
				return
			}
			readCh <- data
		}
	}()

	// Wait longer than PongTimeout while terminal is idle; automatic Pong replies must keep session alive.
	require.Eventually(t, func() bool {
		return pings.Load() >= 3
	}, 2*time.Second, 20*time.Millisecond, "expected server to send multiple Ping frames")

	select {
	case err := <-readErrCh:
		require.FailNowf(t, "idle session closed despite Pong replies", "err=%v", err)
	default:
	}

	require.NoError(t, conn.WriteMessage(websocket.BinaryMessage, []byte("still-alive")))
	select {
	case got := <-readCh:
		assert.Equal(t, []byte("still-alive"), got)
	case err := <-readErrCh:
		require.FailNowf(t, "read failed after idle keepalive", "err=%v", err)
	case <-time.After(2 * time.Second):
		require.FailNow(t, "timed out waiting for echo after keepalive")
	}

	require.NoError(t, conn.Close())
	waitDone(t, handlerDone, "handler should exit cleanly after client close")
}

func TestWebSocket_KeepAlive_PongTimeoutClosesSessionAndTerminal(t *testing.T) {
	t.Parallel()

	var term *transformTerminal
	var termMu sync.Mutex
	wsURL, handlerDone := startWSServer(t, kittyd.Config{
		Logger: &testLogger{},
		SessionFactory: func() (kittyd.Terminal, error) {
			tt := newTransformTerminal(nil)
			termMu.Lock()
			term = tt
			termMu.Unlock()
			return tt, nil
		},
		PingInterval: 30 * time.Millisecond,
		PongTimeout:  90 * time.Millisecond,
		WriteTimeout: 500 * time.Millisecond,
	})

	// Dial and deliberately do NOT call ReadMessage(), so gorilla/websocket never processes Ping or sends Pong.
	conn := dialWS(t, wsURL)
	_ = conn

	waitDone(t, handlerDone, "handler should close session after PongTimeout expires")
	termMu.Lock()
	tt := term
	termMu.Unlock()
	require.NotNil(t, tt)
	assert.True(t, tt.closed.Load(), "terminal should be closed when PongTimeout expires")
}

func TestWebSocket_KeepAlive_DefaultPongTimeoutDerivesFromPingInterval(t *testing.T) {
	t.Parallel()

	var term *transformTerminal
	var termMu sync.Mutex
	wsURL, handlerDone := startWSServer(t, kittyd.Config{
		Logger: &testLogger{},
		SessionFactory: func() (kittyd.Terminal, error) {
			tt := newTransformTerminal(nil)
			termMu.Lock()
			term = tt
			termMu.Unlock()
			return tt, nil
		},
		PingInterval: 35 * time.Millisecond,
		// PongTimeout omitted (0) -> defaults to 2 * PingInterval (70ms).
	})

	conn := dialWS(t, wsURL)
	_ = conn

	waitDone(t, handlerDone, "handler should close session using derived 2*PingInterval PongTimeout")
	termMu.Lock()
	tt := term
	termMu.Unlock()
	require.NotNil(t, tt)
	assert.True(t, tt.closed.Load(), "terminal should be closed on derived PongTimeout")
}

func TestWebSocket_KeepAlive_DisabledWithNegativeIntervals(t *testing.T) {
	t.Parallel()

	wsURL, handlerDone := startWSServer(t, kittyd.Config{
		Logger:         &testLogger{},
		SessionFactory: func() (kittyd.Terminal, error) { return kittyd.NewEchoTerminal(), nil },
		PingInterval:   -1,
		WriteTimeout:   -1,
	})

	conn := dialWS(t, wsURL)
	time.Sleep(120 * time.Millisecond)

	require.NoError(t, conn.WriteMessage(websocket.BinaryMessage, []byte("no-keepalive-ok")))
	_, data, err := conn.ReadMessage()
	require.NoError(t, err)
	assert.Equal(t, []byte("no-keepalive-ok"), data)

	require.NoError(t, conn.Close())
	waitDone(t, handlerDone, "handler should exit cleanly when keepalive disabled")
}
