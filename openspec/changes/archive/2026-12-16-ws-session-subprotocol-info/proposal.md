# Proposal

## Why

`go-kittyd` v0.3.1 已支援透過 `Config.Subprotocols` 協商 WebSocket `Sec-WebSocket-Protocol`（如 `"telnet"`），但 `Config.SessionFactory` 簽章為 `func() (Terminal, error)`，未能將協商結果傳遞給下游終端建立函式。當同一個 `/ws` 端點同時服務內建瀏覽器 `xterm.js`（未協商 subprotocol）與外部 WSS Telnet 客戶端（協商 `subprotocol == "telnet"`）時，下游應用（如 `go-qkmj`）無法針對 Telnet 連線安全啟用主動 IAC 協商、VT100 全列輸出與全形模糊寬度模式（若誤送 IAC 位元組至 `xterm.js` 會產生亂碼）。

## What Changes

- **新增向後相容之 `SessionInfo` 與 `SessionFactoryWithInfo`**：
  - 於 `pkg/kittyd` 新增 `type SessionInfo struct { Subprotocol string }`，承載 WebSocket 升級完成後由伺服器協商出的 subprotocol（未協商時為空字串 `""`）。
  - 新增 `type SessionFactoryWithInfo func(info SessionInfo) (Terminal, error)`，並於 `Config` 新增可選欄位 `SessionFactoryWithInfo`。
- **優先委派與既有 `SessionFactory` 零破壞相容**：
  - `HandleWebsocket` 升級成功後，若 `Config.SessionFactoryWithInfo != nil`，呼叫 `cfg.SessionFactoryWithInfo(SessionInfo{Subprotocol: conn.Subprotocol()})`；否則退回呼叫既有 `Config.SessionFactory()`。
  - 若 `SessionFactoryWithInfo` 與 `SessionFactory` 皆為 `nil`（未經 `getConfig` 直接呼叫 `HandleWebsocket`），仍維持安全記錄錯誤並關閉連線、不 panic。
  - `getConfig` 僅在兩者皆為 `nil` 時補上預設 `EchoTerminal` 工廠，不覆蓋已提供的 `SessionFactoryWithInfo`。

## Capabilities

### New Capabilities

（無新增獨立 capability；本變更擴充既有 `web-terminal-adapter` 規格。）

### Modified Capabilities

- `web-terminal-adapter`: 新增於 WebSocket 升級後透過可選 `SessionFactoryWithInfo(SessionInfo{Subprotocol})` 將協商結果傳遞給下游終端建立函式之需求，並維持既有 `SessionFactory` 完全向後相容。

## Impact

- **受影響程式碼**：僅限 `go-kittyd` 之 `pkg/kittyd/server.go` 及對應測試 `pkg/kittyd/server_test.go`。
- **相容性**：純新增欄位與型別，既有呼叫端無需修改任何程式碼；發布新 minor/patch tag（如 `v0.3.2`）供上游 `go-qkmj` 升級引用。
