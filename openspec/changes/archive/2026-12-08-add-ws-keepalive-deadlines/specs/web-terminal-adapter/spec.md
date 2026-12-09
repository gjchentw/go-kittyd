# web-terminal-adapter Spec Delta

## MODIFIED Requirements

### Requirement: 連線生命週期協同關閉與零洩漏回收
當 WebSocket 客戶端斷線、終端讀取回傳 `io.EOF`、Pong 心跳逾時、寫入逾時或任一側發生不可恢復的讀寫錯誤時，系統 MUST 立即協同關閉連線與對應的 `Terminal` 實例，並確保所有讀寫與心跳背景 goroutine 完整結束，不得發生 goroutine 洩漏或資料競爭。當啟用心跳時，系統 MUST 定期發送 RFC 6455 Ping 控制幀，並於初始連線及每次收到 Pong 或客戶端訊息時展延讀取逾時；所有 WebSocket 寫入（含 Binary 與 Ping）MUST 經由互斥同步並套用寫入逾時。

#### Scenario: 客戶端主動關閉連線時同步回收終端資源
- **WHEN** WebSocket 客戶端主動關閉連線，而對應的 `Terminal.Read` 仍處於阻塞等待狀態
- **THEN** 系統主動關閉該 `Terminal` 以解除讀取阻塞，待雙向串流與心跳背景任務皆結束後返回處理函式

#### Scenario: 終端輸出結束時同步關閉 WebSocket 連線
- **WHEN** 終端後端完成輸出並於 `Terminal.Read` 回傳 `io.EOF`，而客戶端尚未主動斷線
- **THEN** 系統主動關閉 WebSocket 連線以解除訊息讀取阻塞，並於所有背景任務回收完成後返回處理函式

#### Scenario: 終端寫入失敗時中止工作階段並清理資源
- **WHEN** 客戶端送出 Binary 資料後 `Terminal.Write` 回傳錯誤
- **THEN** 系統記錄錯誤、協同關閉連線與 `Terminal`，並完整回收所有背景任務

#### Scenario: 客戶端正常回覆 Pong 時維持閒置連線不斷線
- **WHEN** 啟用短間隔 Ping/Pong（例如 `PingInterval=50ms`、`PongTimeout=150ms`），終端處於閒置無輸出狀態而客戶端持續自動回覆 Pong 超過多個心跳週期
- **THEN** 連線保持暢通不斷線，且後續 Binary 雙向透傳仍正常運作

#### Scenario: 客戶端失聯未回覆 Pong 時於逾時後自動斷線並回收終端
- **WHEN** 啟用 Ping/Pong 心跳後，客戶端停止回覆 Pong（模擬半開 TCP 斷網）且終端無輸出
- **THEN** 伺服器於 `PongTimeout` 屆滿後因讀取逾時中止 WebSocket 讀取迴圈、呼叫 `Terminal.Close()` 並回收所有 goroutine

#### Scenario: 負值組態明確停用心跳或寫入逾時
- **WHEN** 呼叫端設定 `PingInterval < 0` 或 `WriteTimeout < 0`
- **THEN** 系統不啟動背景 Ping 迴圈（或不套用寫入逾時），既有雙向串流與關閉回收行為維持正常

### Requirement: 預設安全組態與內建參考終端實作
系統 MUST 在 `Config` 欄位為零值時自動套用預設實作（`EchoTerminal`、內嵌前端資產、`log.Default()`、`PingInterval=30s`、`PongTimeout=2*PingInterval` 與 `WriteTimeout=10s`）；內建 `EchoTerminal` MUST 提供迴圈回聲終端語意，內建 `OSCommandTerminal` MUST 透過 PTY 執行外部指令、注入 `TERM=xterm-kitty`、於 `Resize` 驗證行列數有效範圍防止整數溢位，並於 `Close` 釋放 PTY 與子程序。

#### Scenario: 零值組態自動套用內建預設值
- **WHEN** 呼叫 `New(Config{})` 並分別透過 `WS` 與 `Dist` 互動
- **THEN** 系統自動以 `EchoTerminal` 處理 WebSocket 串流、套用預設 Ping/Pong 心跳與寫入逾時、以內嵌前端資產回應 `/dist/`，並使用預設記錄器

#### Scenario: EchoTerminal 提供完整迴圈讀寫與關閉語意
- **WHEN** 對 `NewEchoTerminal()` 依序呼叫 `Write`、`Read`、`Resize` 與 `Close`
- **THEN** `Read` 讀回與 `Write` 相同的位元組、`Resize` 回傳 `nil`，且 `Close` 後再次 `Read` 回傳 `io.EOF`、再次 `Write` 回傳錯誤

#### Scenario: OSCommandTerminal 啟動 PTY 並支援讀寫與合法尺寸調整
- **WHEN** 以有效指令建立 `NewOSCommandTerminal(cmd)` 並呼叫 `Resize(24, 80)`、`Write`、`Read` 與 `Close`
- **THEN** 子程序於 PTY 中執行且環境包含 `TERM=xterm-kitty`，`Resize` 成功更新視窗尺寸，資料可透過 PTY 讀寫，且 `Close` 釋放資源

#### Scenario: OSCommandTerminal 拒絕非法或超出範圍的視窗尺寸
- **WHEN** 對 `OSCommandTerminal` 呼叫 `Resize` 並傳入小於等於 0 或超過 16 位元無號整數上限（65535）的 `rows` 或 `cols`
- **THEN** `Resize` 回傳明確錯誤而不執行溢位轉型或底層系統呼叫
