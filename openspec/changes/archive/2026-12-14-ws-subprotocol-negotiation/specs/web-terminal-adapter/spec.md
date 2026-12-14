# Spec Delta

## ADDED Requirements

### Requirement: WebSocket Subprotocol 可組態協商回應
系統 MUST 於 `Config` 提供可選的 `Subprotocols []string` 欄位；於 `HandleWebsocket` 執行 WebSocket 升級時，系統 SHALL 將 `Config.Subprotocols` 傳遞至 `websocket.Upgrader.Subprotocols`，依 RFC 6455 §4.1 與客戶端請求標頭 `Sec-WebSocket-Protocol` 協商並於 HTTP `101 Switching Protocols` 回應中回傳相符之 subprotocol；當 `Config.Subprotocols` 為空值或無匹配項目時，系統 MUST NOT 回傳 `Sec-WebSocket-Protocol` 標頭，維持既有升級行為。

#### Scenario: 客戶端請求 telnet subprotocol 且伺服器啟用協商時正確回應
- **WHEN** `Config.Subprotocols` 設定為 `[]string{"telnet"}`，且用戶端以 `Sec-WebSocket-Protocol: telnet`（或包含 `telnet` 的逗號分隔清單）請求升級 `GET /ws`
- **THEN** 伺服器回傳 HTTP `101 Switching Protocols`，且回應標頭包含 `Sec-WebSocket-Protocol: telnet`，終端工作階段正常建立

#### Scenario: 未設定 Subprotocols 或無匹配項目時不回傳該標頭
- **WHEN** `Config.Subprotocols` 為 `nil`/空切片，或用戶端請求的 `Sec-WebSocket-Protocol` 均不在 `Config.Subprotocols` 清單內
- **THEN** 伺服器仍正常完成 WebSocket 升級（HTTP `101 Switching Protocols`），且回應標頭不包含 `Sec-WebSocket-Protocol`
