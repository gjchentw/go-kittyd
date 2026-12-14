# Tasks

## 1. WebSocket Subprotocol 協商（TDD）

- [x] 1.1 [RED] 在 `pkg/kittyd/server_test.go` 新增表格驅動測試，驗證：
  - `Config.Subprotocols = []string{"telnet"}` 且請求帶 `Sec-WebSocket-Protocol: telnet`（與多值清單）時，HTTP `101` 回應含 `Sec-WebSocket-Protocol: telnet` 且連線可雙向通訊
  - `Config.Subprotocols` 為 `nil`/空值，或請求不匹配時，HTTP `101` 回應不含 `Sec-WebSocket-Protocol` 且仍正常升級
  - 呼叫端於 `New(cfg)` 後修改原始切片不影響已建立實例（驗證 `slices.Clone` 防禦性拷貝）
- [x] 1.2 [GREEN] 於 `pkg/kittyd/server.go` 的 `Config` 新增 `Subprotocols []string`，在 `getConfig` 以 `slices.Clone(cfg.Subprotocols)` 防禦性複製，並於 `HandleWebsocket` 傳入 `websocket.Upgrader.Subprotocols`
- [x] 1.3 [REFACTOR] 執行 `make test-race` 與 `make check`，確認通過並無 race/lint 問題

## 2. 發布前驗證

- [x] 2.1 確認 `git diff` 僅包含本變更範圍，且無多餘相依變動，準備發布新 tag 供下游 `go-qkmj` 升級
