# Design

## Context

`pkg/kittyd/server.go` 在 `HandleWebsocket` 中已完成 `upgrader.Upgrade(c.Writer, c.Request, nil)`，此處 `conn.Subprotocol()` 已持有 RFC 6455 協商出的最終 subprotocol 字串，但 `cfg.SessionFactory()` 並無參數可接收該資訊（動機見 `proposal.md - Why`）。

## Goals / Non-Goals

**Goals:**
- 以最小、零破壞性的公開 API 擴充，將 `conn.Subprotocol()` 透過具名值結構 `SessionInfo` 傳遞給下游終端工廠。
- 維持 `getConfig` 預設 `EchoTerminal` 與直接呼叫 `HandleWebsocket` 時的 nil-safety。

**Non-Goals:**
- 不在 `go-kittyd` 實作任何 Telnet IAC 解析、編碼轉換或終端渲染邏輯（維持 `go-kittyd` 為後端無關的純 WebSocket 終端轉接層）。
- 不修改既有 `SessionFactory func() (Terminal, error)` 簽章。

## Decisions

### 1. 採具名結構 `SessionInfo` 而非裸 `string` 參數

```go
// SessionInfo carries negotiated WebSocket connection metadata for terminal session creation.
type SessionInfo struct {
	Subprotocol string
}

// SessionFactoryWithInfo creates a new terminal session using negotiated WebSocket connection metadata.
type SessionFactoryWithInfo func(info SessionInfo) (Terminal, error)
```

- **理由**：未來若需擴充傳遞其他連線中繼資料（例如遠端位址、連線 context 等），新增欄位不會破壞既有的函式簽章。
- **優先序**：於 `HandleWebsocket` 提取輔助函式 `cfg.createSession(conn.Subprotocol())`：
  1. 若 `cfg.SessionFactoryWithInfo != nil`，呼叫 `cfg.SessionFactoryWithInfo(SessionInfo{Subprotocol: subprotocol})`。
  2. 否則若 `cfg.SessionFactory != nil`，呼叫 `cfg.SessionFactory()`。
  3. 兩者皆為 `nil` 時回傳明確內部狀態讓 `HandleWebsocket` 記錄錯誤並關閉連線（與既有行為一致）。
- **`getConfig` 調整**：僅在 `cfg.SessionFactory == nil && cfg.SessionFactoryWithInfo == nil` 時填入預設 `EchoTerminal` 工廠。

## Risks / Trade-offs

- **[風險] 下游誤以為 `SessionFactoryWithInfo` 與 `SessionFactory` 會同時被呼叫** → **緩解**：於 GoDoc 與規格明確定義 `SessionFactoryWithInfo` 優先於 `SessionFactory`，並以單元測試鎖定。
