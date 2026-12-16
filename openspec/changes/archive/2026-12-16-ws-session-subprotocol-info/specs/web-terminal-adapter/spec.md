# Spec Delta

## ADDED Requirements

### Requirement: 透過 SessionInfo 將協商後之 WebSocket Subprotocol 傳遞給工作階段工廠
系統 MUST 於 `pkg/kittyd` 提供 `SessionInfo` 結構（至少包含 `Subprotocol string`）與可選工廠函式 `Config.SessionFactoryWithInfo func(info SessionInfo) (Terminal, error)`。於 `HandleWebsocket` 完成 WebSocket 升級後，若 `Config.SessionFactoryWithInfo != nil`，系統 SHALL 呼叫該工廠並傳入 `SessionInfo{Subprotocol: conn.Subprotocol()}`；若為 `nil` 則退回呼叫既有 `Config.SessionFactory()`；兩者皆為 `nil` 時 MUST 安全記錄錯誤並關閉連線而不引發 panic。

#### Scenario: 協商 telnet subprotocol 時將結果傳入 SessionFactoryWithInfo
- **WHEN** `Config.Subprotocols` 設為 `[]string{"telnet"}` 且設定 `Config.SessionFactoryWithInfo`，用戶端分別以 `Sec-WebSocket-Protocol: telnet` 與未帶 `Sec-WebSocket-Protocol` 升級 `GET /ws`
- **THEN** 帶 `telnet` 的連線呼叫 `SessionFactoryWithInfo` 收到 `SessionInfo{Subprotocol: "telnet"}`，未帶標頭的連線收到 `SessionInfo{Subprotocol: ""}`，且兩者均正常完成雙向串流

#### Scenario: 同時設定兩種工廠時優先使用 SessionFactoryWithInfo 且單獨設定舊工廠完全相容
- **WHEN** 測試一同時提供 `SessionFactoryWithInfo` 與 `SessionFactory`；測試二僅提供舊有 `SessionFactory`；測試三兩者皆為 `nil` 直接呼叫 `HandleWebsocket`
- **THEN** 測試一僅呼叫 `SessionFactoryWithInfo`；測試二照常呼叫 `SessionFactory`；測試三記錄錯誤並安全關閉連線且不發生 panic
