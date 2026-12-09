# Design: WebSocket Ping/Pong 心跳探測與讀寫逾時保護

## Context

詳見 `proposal.md`。目前 `pkg/kittyd/server.go` 的 `HandleWebsocket` 僅啟動 `pumpTerminalToWS` 與 `pumpWSToTerminal` 兩條 goroutine，直接使用未設 deadline 的 `conn.ReadMessage()` 與 `conn.WriteMessage()`。`go-kittyd` 須維持 Go 1.24 相容性、零業務邏輯與 `Config{}` 零值開箱即用之相容性契約。

## Goals / Non-Goals

**Goals:**
- 為所有 WebSocket 終端會話提供預設啟用、可客製且可關閉的 RFC 6455 Ping/Pong 心跳探測與寫入逾時。
- 嚴格遵守 `gorilla/websocket` 單一寫入者併發不變量，避免 `BinaryMessage` 與 `PingMessage` 併發寫入引發資料競爭。
- 維持 `IKittyd`、`Terminal`、`Features` 介面及內嵌前端資產零破壞性變更（瀏覽器 WebSocket 協定堆疊原生回覆 Pong）。

**Non-Goals:**
- 不於前端新增應用層 JSON ping/pong 協定（RFC 6455 原生 Ping/Pong 更輕量且對任意 WebSocket 客戶端通用）。
- 不變更 `Config` 建構介面為 Functional Options（沿用既有 struct `Config` 以保持 v0.2.x 向下相容）。

## Decisions

### 1. 零值安全之 `Config` 欄位語意

- **決定**：於 `kittyd.Config` 新增：
  - `PingInterval time.Duration`：`0` → 預設 `30 * time.Second`；`< 0` → 停用心跳（不啟動 Ping 迴圈，亦不設定讀取逾時）。
  - `PongTimeout time.Duration`：心跳啟用時，`<= 0` → 預設 `2 * resolvedPingInterval`（使預設 `30s` 對應 `60s`，且測試使用短間隔如 `40ms` 時自動對應 `80ms` 不需額外調整）。
  - `WriteTimeout time.Duration`：`0` → 預設 `10 * time.Second`；`< 0` → 停用寫入逾時。
- **替代方案考量**：
  - *以 `0` 代表停用*：會讓既有使用 `Config{}` 的下游專案預設沒有斷網偵測，不符合「預設安全組態」原則，故採用 `0` 為安全預設、`< 0` 顯式停用（與 Go `net.ListenConfig.KeepAlive` 慣例一致）。

### 2. 寫入互斥封裝（`wsConnWriter`）與背景 Ping 迴圈

- **決定**：於 `HandleWebsocket` 建立輕量封裝 `wsConnWriter`（持有 `mu sync.Mutex`、`conn *websocket.Conn`、`writeTimeout time.Duration`），統一提供 `writeMessage(msgType int, data []byte) error`：
  1. 鎖定 `mu`；
  2. 若 `writeTimeout > 0`，先呼叫 `conn.SetWriteDeadline(time.Now().Add(writeTimeout))`（錯誤立即回傳）；
  3. 呼叫 `conn.WriteMessage(msgType, data)` 並回傳結果。
- `pumpTerminalToWS` 與 `pumpWSPing` 皆透過同一 `wsConnWriter` 寫入，確保 100% 單一寫入者安全。
- `pumpWSPing` 獨立監聽 `time.NewTicker(pingInterval)` 與 `<-pingStop`（於 `closeSession` 關閉），即使 `term.Read(buf)` 長時間阻塞（閒置終端）仍能準時發送 Ping；寫入失敗立即觸發 `closeSession()` 並結束。
- **替代方案考量**：
  - *改用 `conn.WriteControl` 不加鎖*：雖 `gorilla/websocket` 內部對控制幀另有短鎖，但與 `WriteMessage` 寫入逾時互動較不直覺且不易於單一位置統一錯誤包裝與測試；以明確 `wsConnWriter` 鎖定所有寫入最簡潔且在 `-race` 下完全可驗證。

### 3. 讀取逾時與 Pong Handler

- **決定**：心跳啟用時，於升級後、啟動 `pumpWSToTerminal` 前：
  1. 設定初始 `conn.SetReadDeadline(time.Now().Add(pongTimeout))`（若設定失敗立即記錄錯誤並關閉會話）。
  2. 註冊 `conn.SetPongHandler(func(string) error { return conn.SetReadDeadline(time.Now().Add(pongTimeout)) })`。
  3. `pumpWSToTerminal` 每次成功讀入用戶端訊息時亦同步展延 `SetReadDeadline`，確保持續互動不會誤判失聯。
  4. 當 `conn.ReadMessage()` 因逾時或連線關閉回傳錯誤時，檢查 `net.Error` 逾時並記錄簡明除錯／警告日誌，隨即透過 `defer closeSession()` 關閉 `Terminal` 與 `pingStop`，待 `wg.Wait()` 完整回收全部 3 條 goroutine。

## Risks / Trade-offs

- **[Risk] 既有測試中若有未讀取連線（模擬不回 Pong）但預期存活超過 `PongTimeout` 的測試**
  → Mitigation：既有測試多在毫秒內結束且預設 `PongTimeout` 為 `60s`，不受影響；新增心跳專屬測試則注入 `PingInterval=30ms`、`PongTimeout=80ms` 快速穩定驗證，不拖慢測試套件。
- **[Risk] `WriteTimeout` 期間某筆超大輸出與 Ping 競爭 `wsConnWriter.mu`**
  → Mitigation：終端輸出單次 `Read` 上限為 `4096` bytes，正常網路下微秒級完成；若對端真的停滯寫滿緩衝，於 `WriteTimeout` 內即快速失敗並回收連線，反而避免了原版無限阻塞風險。
