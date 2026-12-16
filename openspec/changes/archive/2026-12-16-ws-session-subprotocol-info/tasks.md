# Tasks

## 1. WebSocket Subprotocol 工作階段中繼資料傳遞（TDD）

- [x] 1.1 [RED] 於 `pkg/kittyd/server_test.go` 新增表格驅動測試，驗證：`SessionFactoryWithInfo` 於協商 `"telnet"` 時收到 `SessionInfo{Subprotocol: "telnet"}`、未帶標頭時收到 `SessionInfo{Subprotocol: ""}`、同時設定兩種工廠時優先呼叫 `SessionFactoryWithInfo`、僅設定舊 `SessionFactory` 維持相容、兩者皆為 `nil` 時安全關閉不 panic，以及工廠回傳錯誤時照常送出錯誤訊息並關閉連線；執行 `go test ./pkg/kittyd` 確認失敗。
- [x] 1.2 [GREEN] 於 `pkg/kittyd/server.go` 新增 `SessionInfo`、`SessionFactoryWithInfo`、`Config.SessionFactoryWithInfo`，更新 `getConfig` 與 `HandleWebsocket` 委派邏輯；執行 `make test-race` 確認全套件綠燈。
- [x] 1.3 [REFACTOR] 檢視命名、GoDoc 與 `use-modern-go` 風格，確認零冗餘分支；再跑 `make test-race`。

## 2. Pre-Archive 品質閘門與審查

- [x] 2.1 執行 `make check` 與 `GOWORK=off make check`，確認 `fmt-check`、`vet`、`lint` 與覆蓋率全數通過，且 `go.mod` 無本機 `replace` 指令。
- [x] 2.2 對完整 `git diff` 執行 `code-review-and-quality` 五軸審查並解決所有 Critical／High 問題。

## Workflow follow-up

- 審查通過後執行 `openspec archive ws-session-subprotocol-info --yes`，提交、推送並發布新版本 tag（例如 `v0.3.2`）供 `go-qkmj` 升級依賴。
