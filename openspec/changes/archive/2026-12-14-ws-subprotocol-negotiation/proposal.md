# Proposal

## Why

如 `waterball` 等基於 BBS / Telnet-over-WebSocket 的 `wss://` 客戶端在握手時會攜帶 `Sec-WebSocket-Protocol: telnet` 標頭，但 `go-kittyd` 目前的 `websocket.Upgrader` 未設定 `Subprotocols`，升級回應（HTTP `101 Switching Protocols`）不會協商並回傳該標頭，可能導致嚴格檢查 subprotocol 的客戶端或反向代理斷線。

## What Changes

- 於 `kittyd.Config` 新增可選欄位 `Subprotocols []string`，用於設定 WebSocket 升級時允許協商的 subprotocol 優先順序清單（零值維持既有行為，不回傳 `Sec-WebSocket-Protocol`）。
- 於 `Config.HandleWebsocket` 建立 `websocket.Upgrader` 時傳入 `Subprotocols: cfg.Subprotocols`，並於升級後維持既有 `BinaryMessage`／`TextMessage`／Ping／Pong 行為不變。
- 不含任何破壞性變更（零值完全向下相容）。

## Capabilities

### New Capabilities

（無）

### Modified Capabilities

- `web-terminal-adapter`: 新增可組態的 WebSocket `Sec-WebSocket-Protocol` subprotocol 協商要求，支援下游（如 `go-qkmj`）啟用 `telnet` subprotocol 回應，同時維持預設不回傳的向下相容性。

## Impact

- 受影響程式碼：`pkg/kittyd/server.go` 與對應單元測試 `pkg/kittyd/server_test.go`。
- 公開 API：`kittyd.Config` 新增可選欄位 `Subprotocols []string`。
- 下游相依：`go-qkmj` 在整合此欄位並發布 `go-kittyd` 新版本（例如 `v0.3.1`）後即可啟用 `telnet` subprotocol 協商。
