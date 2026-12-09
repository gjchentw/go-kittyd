# Tasks: 為 WebSocket 終端連線新增 Ping/Pong 心跳探測與讀寫逾時保護

## 1. WebSocket 心跳組態與執行緒安全讀寫逾時實作（`pkg/kittyd`）

- [x] 1.1 以 TDD 修改 `pkg/kittyd/server.go` 與 `pkg/kittyd/websocket_test.go`：於 `Config` 新增 `PingInterval`（`0` 預設 `30s`、`< 0` 停用）、`PongTimeout`（`<= 0` 預設 `2 * PingInterval`）與 `WriteTimeout`（`0` 預設 `10s`、`< 0` 停用）欄位並於 `getConfig`／心跳解析函式套用預設；新增執行緒安全之 `wsConnWriter` 統一序列化 Binary 與 Ping 寫入及 `SetWriteDeadline`；於 `HandleWebsocket` 註冊 `SetPongHandler`、設定初始與每次收訊之 `SetReadDeadline`，並新增可協同中止之 `pumpWSPing` 背景迴圈；補齊正常 Pong 續命、無回應 Pong 逾時自動關閉與回收 `Terminal`、負值停用心跳及寫入逾時測試後執行 `make test-race` 通過

## 2. 全專案品質閘門與規格驗證

- [x] 2.1 執行完整品質閘門：`make check`、`make coverage-check`、`GOWORK=off make check` 與 `openspec validate add-ws-keepalive-deadlines --strict` 全部通過

## Workflow follow-up

- 完成所有任務並執行五軸 `code-review-and-quality` 審查（清零 Critical / High 項目）後，執行 `openspec-archive-change` 同步主規格、提交並標記 `v0.2.2`，再銜接下游 `go-qkmj` 變更。
