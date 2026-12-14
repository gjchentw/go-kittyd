# Design

## Context

詳見 [proposal.md](./proposal.md) 的動機說明。`go-kittyd` 目前於 `pkg/kittyd/server.go` 的 `Config.HandleWebsocket` 中建立 `websocket.Upgrader{CheckOrigin: cfg.CheckOrigin}`，未指定 `Subprotocols`。

## Goals / Non-Goals

**Goals:**
- 以最小變動在 `kittyd.Config` 暴露 `Subprotocols []string`，直接交由 `gorilla/websocket` 的原生 `Upgrader.Subprotocols` 處理 RFC 6455 §4.1 協商。
- 零值完全保持既有行為，不影響未設定此欄位的既有下游。

**Non-Goals:**
- 不在 `go-kittyd` 內建 Telnet IAC 解析（`go-kittyd` 是通用 PTY-over-WS 轉接層，不應假設上游/下游串流禁止原始 `0xFF` 位元組；Telnet IAC 由需要的下游如 `go-qkmj` 處理）。
- 不拒絕未匹配 subprotocol 的連線（遵循 `gorilla/websocket` 既有行為：無匹配時省略回應標頭，仍正常升級）。

## Decisions

### Decision 1: 重用 `gorilla/websocket` 原生 `Upgrader.Subprotocols`
- **做法**: 在 `Config` 新增 `Subprotocols []string`，於 `HandleWebsocket` 設定 `upgrader.Subprotocols = cfg.Subprotocols`（複製或直接唯讀傳遞；為避免呼叫端於啟動後就地修改切片造成 data race，可在 `getConfig` 或 `HandleWebsocket` 以 `slices.Clone` 防禦性拷貝，符合 Go 1.24 `go.mod`）。
- **替代方案**: 手動解析 `r.Header.Get("Sec-WebSocket-Protocol")` 並傳入 `responseHeader`。放棄原因：重複造輪子且容易遺漏大小寫、多值標頭與優先序細節，而 `gorilla/websocket` 已內建符合 RFC 6455 的實作。

### Decision 2: 不強制新增 `Subprotocol` 必填檢查
- **做法**: `Subprotocols` 為零值時不設置回應標頭；用戶端未送或送不支援的 subprotocol 時仍完成升級。
- **原因**: 瀏覽器 `xterm.js` 前端不送 `Sec-WebSocket-Protocol`，且既有非 Telnet 用戶端必須維持向下相容。

## Risks / Trade-offs

- [呼叫端在多 goroutine 併發下修改 `Config.Subprotocols` 切片] → 在 `New(cfg)` / `getConfig` 使用 `slices.Clone(cfg.Subprotocols)` 隔離外部參考，消除 data race 風險。
- [發布順序相依] → 下游 `go-qkmj` 需等待 `go-kittyd` 新 tag 發布並更新 `go.mod` 後，才能在 `GOWORK=off` 模式下通過建置。
