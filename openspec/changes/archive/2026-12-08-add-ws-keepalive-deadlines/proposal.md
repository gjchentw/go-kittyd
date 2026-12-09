# Proposal: 為 WebSocket 終端連線新增 Ping/Pong 心跳探測與讀寫逾時保護

## Why

目前 `go-kittyd` 的 WebSocket 雙向串流（`HandleWebsocket`、`pumpTerminalToWS`、`pumpWSToTerminal`）未設定 RFC 6455 Ping/Pong 心跳、讀取逾時（`SetReadDeadline`）與寫入逾時（`SetWriteDeadline`）。當瀏覽器端因斷網、休眠、NAT 逾時或經過 L7 反向代理產生半開 TCP 連線且終端處於閒置（無輸出）狀態時，伺服器端無法及時偵測對端已失聯，導致後端 `Terminal` 會話長期殘留。

## What Changes

- 於 `kittyd.Config` 新增三個完全向下相容的可選欄位（零值安全）：
  - `PingInterval time.Duration`：伺服器定期發送 WebSocket Ping 控制幀的間隔（`0` 預設為 `30s`；`< 0` 停用心跳探測）。
  - `PongTimeout time.Duration`：初始與每次收到 Pong／用戶端訊息後展延之讀取逾時上限（`0` 預設為 `2 * PingInterval`）。
  - `WriteTimeout time.Duration`：每次寫入 WebSocket Binary 或 Ping 幀的寫入逾時上限（`0` 預設為 `10s`；`< 0` 停用寫入逾時）。
- 於 `HandleWebsocket` 實作執行緒安全之 WebSocket 寫入互斥與背景 Ping 迴圈，搭配 `SetPongHandler` 及讀取逾時展延；當 Pong 逾時或 Ping／Binary 寫入失敗時，立即執行既有的協同關閉流程（`closeSession`）並確保所有背景 goroutine 零洩漏回收。
- 補齊 `pkg/kittyd/websocket_test.go` 的單元與整合測試（涵蓋正常 Pong 續命、無回應 Pong 逾時自動斷線、停用心跳模式與寫入逾時回收，並於 `-race` 下零競態）。

## Capabilities

### New Capabilities

（無）

### Modified Capabilities

- `web-terminal-adapter`：擴充「連線生命週期協同關閉與零洩漏回收」與「預設安全組態與內建參考終端實作」，納入可組態 WebSocket Ping/Pong 心跳探測、Pong 讀取逾時與寫入逾時保護，且零值 `Config{}` 預設自動啟用合理心跳與逾時參數。

## Impact

- 影響檔案：`pkg/kittyd/server.go`、`pkg/kittyd/websocket_test.go`（零破壞性變更，`IKittyd`、`Terminal`、`Features` 介面及內嵌前端資產完全不變，瀏覽器原生自動回覆 RFC 6455 Pong）。
- 下游相依：待本變更完成驗證並發布 `go-kittyd v0.2.2` 後，下游 `go-qkmj` 的 `internal/adapter/web` 可直接組態與享用 WebSocket 心跳逾時偵測。
