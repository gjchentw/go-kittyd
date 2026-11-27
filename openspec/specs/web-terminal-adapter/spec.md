# web-terminal-adapter Specification

## Purpose

提供後端無關、零前端建置門檻的 Web／WebSocket 終端轉接能力（`web-terminal-adapter`），將瀏覽器終端呈現與 WebSocket 雙向串流／控制協定從具體終端服務徹底解耦，使任何 Go 應用可透過 `ginmill` 模組掛載或獨立伺服器模式即插即用地公開終端介面。

## Requirements

### Requirement: 後端無關的終端契約與多後端解耦
系統 MUST 僅透過最小終端契約 `Terminal`（`io.ReadWriteCloser` 與 `Resize(rows, cols int) error`）及每連線工作階段工廠 `SessionFactory` 與終端後端互動，不得於轉接層耦合特定下游業務邏輯；同一套轉接器與前端介面 MUST 能僅透過抽換 `SessionFactory` 即無縫切換不同終端實作。

#### Scenario: 每條 WebSocket 連線獨立建立終端工作階段
- **WHEN** 兩位客戶端先後連線至 `GET /ws`
- **THEN** 系統為每條連線各自呼叫一次 `SessionFactory`，兩條連線分別綁定獨立的 `Terminal` 實例且資料流互不干擾

#### Scenario: 同一轉接器無縫替換不同終端後端實作
- **WHEN** 呼叫端分別以兩種不同的 `Terminal` 實作（例如 `EchoTerminal` 與自訂轉換終端）建立 `kittyd` 並掛載執行
- **THEN** 兩者皆能透過相同的 `GET /ws` 協定完成雙向互動，無需修改轉接器或前端資產

#### Scenario: 工作階段工廠建立失敗時安全回報並中止連線
- **WHEN** WebSocket 升級成功，但 `SessionFactory` 回傳錯誤
- **THEN** 系統記錄錯誤、透過 WebSocket 文字訊息回傳包含失敗原因的錯誤通知，並關閉該連線

#### Scenario: 未提供工作階段工廠時安全中止連線
- **WHEN** 呼叫端直接以 `SessionFactory` 為 `nil` 的 `Config` 處理已升級的 WebSocket 連線
- **THEN** 系統記錄錯誤並立即關閉連線，不引發 nil pointer panic

### Requirement: 雙向 WebSocket 終端串流與視窗尺寸控制協定
系統 MUST 透過 `GET /ws` 升級合法 WebSocket 請求，以 Binary 訊息雙向透傳原始終端位元組流，並以 Text 訊息解析 JSON 視窗尺寸控制事件（`{"type":"resize","rows":<int>,"cols":<int>}`）呼叫 `Terminal.Resize`；對於非合法 WebSocket 升級請求 MUST 安全拒絕且不得 panic。

#### Scenario: 雙向二進位終端資料透傳
- **WHEN** 已連線的 WebSocket 客戶端送出 Binary 訊息，且終端後端產生輸出位元組
- **THEN** 客戶端送出的位元組原樣寫入 `Terminal.Write`，且 `Terminal.Read` 讀出的位元組原樣以 Binary 訊息送回客戶端

#### Scenario: 接收 JSON 視窗尺寸控制訊息並轉發調整
- **WHEN** 客戶端送出內容為 `{"type":"resize","rows":30,"cols":100}` 的 Text 訊息
- **THEN** 系統呼叫對應工作階段的 `Terminal.Resize(30, 100)`，且不將該控制訊息寫入終端輸入流

#### Scenario: 忽略格式錯誤或未知類型的文字控制訊息
- **WHEN** 客戶端送出無效 JSON 或 `type` 非 `"resize"` 的 Text 訊息
- **THEN** 系統忽略該訊息、維持連線暢通，且不呼叫 `Terminal.Resize` 或 `Terminal.Write`

#### Scenario: 非 WebSocket 升級請求安全拒絕
- **WHEN** 客戶端以一般 HTTP `GET /ws`（不含 WebSocket 升級標頭）發送請求
- **THEN** 系統回應 HTTP `400 Bad Request` 且不引發 panic

### Requirement: 連線生命週期協同關閉與零洩漏回收
當 WebSocket 客戶端斷線、終端讀取回傳 `io.EOF` 或任一側發生不可恢復的讀寫錯誤時，系統 MUST 立即協同關閉連線與對應的 `Terminal` 實例，並確保所有讀寫背景 goroutine 完整結束，不得發生 goroutine 洩漏或資料競爭。

#### Scenario: 客戶端主動關閉連線時同步回收終端資源
- **WHEN** WebSocket 客戶端主動關閉連線，而對應的 `Terminal.Read` 仍處於阻塞等待狀態
- **THEN** 系統主動關閉該 `Terminal` 以解除讀取阻塞，待雙向背景任務皆結束後返回處理函式

#### Scenario: 終端輸出結束時同步關閉 WebSocket 連線
- **WHEN** 終端後端完成輸出並於 `Terminal.Read` 回傳 `io.EOF`，而客戶端尚未主動斷線
- **THEN** 系統主動關閉 WebSocket 連線以解除訊息讀取阻塞，並於資源回收完成後返回處理函式

#### Scenario: 終端寫入失敗時中止工作階段並清理資源
- **WHEN** 客戶端送出 Binary 資料後 `Terminal.Write` 回傳錯誤
- **THEN** 系統記錄錯誤、協同關閉連線與 `Terminal`，並完整回收所有背景任務

### Requirement: 內嵌前端靜態資產供應與零建置門檻
系統 MUST 預設透過 `go:embed` 內嵌預編譯瀏覽器終端資產並於 `GET /dist/*filepath` 提供服務，使下游 Go 消費端無需安裝 Node.js 即可建置執行；同時 MUST 允許透過 `Config.Dist` 注入自訂 `http.FileSystem` 取代內嵌資產。

#### Scenario: 預設設定直接供應內嵌前端資產
- **WHEN** 使用預設組態啟動並向 `GET /dist/` 或 `GET /dist/index.html` 發送請求
- **THEN** 系統以 HTTP `200 OK` 回傳內嵌的前端入口 HTML 內容

#### Scenario: 透過自訂檔案系統覆寫前端靜態資產
- **WHEN** 呼叫端於 `Config.Dist` 提供自訂 `http.FileSystem` 並向 `GET /dist/<custom-file>` 發送請求
- **THEN** 系統剝除 `/dist` 前綴並供應自訂檔案系統中的對應檔案內容

### Requirement: 雙模式掛載與獨立伺服器生命週期管理
系統 MUST 同時支援透過 `ginmill`（`New` + `Features(IKittyd)`）以可插拔路由模組掛載至既有 Gin 應用，以及透過 `Start(addr, cfg)` 啟動獨立 HTTP 伺服器（預設監聽 `:8080`、`/` 以 `301` 導向 `/dist/`、設定 `ReadHeaderTimeout`），並於獨立模式支援 `SIGHUP` 重載回呼與 `SIGINT`/`SIGTERM` 優雅關閉。

#### Scenario: 透過 ginmill 掛載至既有 Gin 應用並與其他路由共存
- **WHEN** 下游應用以 `Features(New(cfg))` 掛載至既有 `gin.Engine`，且該引擎同時註冊了應用自身的健康檢查或業務路由
- **THEN** 既有業務路由與 `GET /ws`、`GET /dist/*filepath` 皆正常運作且互不干擾

#### Scenario: 獨立模式支援根路徑導向與 POSIX 訊號處理
- **WHEN** 以 `Start` 啟動獨立伺服器並依序請求 `GET /`、送出 `SIGHUP` 與送出 `SIGTERM`
- **THEN** `GET /` 回應 `301 Moved Permanently` 導向 `/dist/`，`SIGHUP` 觸發 `Config.OnReload` 回呼且服務保持運行，`SIGTERM` 執行優雅關閉並回傳 `nil`

#### Scenario: 獨立模式位址留空時套用預設監聽位址
- **WHEN** 呼叫 `Start("", cfg)` 時未指定監聽位址
- **THEN** 系統預設使用 `:8080` 作為伺服器監聽位址

### Requirement: 預設安全組態與內建參考終端實作
系統 MUST 在 `Config` 欄位為零值時自動套用預設實作（`EchoTerminal`、內嵌前端資產與 `log.Default()`）；內建 `EchoTerminal` MUST 提供迴圈回聲終端語意，內建 `OSCommandTerminal` MUST 透過 PTY 執行外部指令、注入 `TERM=xterm-kitty`、於 `Resize` 驗證行列數有效範圍防止整數溢位，並於 `Close` 釋放 PTY 與子程序。

#### Scenario: 零值組態自動套用內建預設值
- **WHEN** 呼叫 `New(Config{})` 並分別透過 `WS` 與 `Dist` 互動
- **THEN** 系統自動以 `EchoTerminal` 處理 WebSocket 串流、以內嵌前端資產回應 `/dist/`，並使用預設記錄器

#### Scenario: EchoTerminal 提供完整迴圈讀寫與關閉語意
- **WHEN** 對 `NewEchoTerminal()` 依序呼叫 `Write`、`Read`、`Resize` 與 `Close`
- **THEN** `Read` 讀回與 `Write` 相同的位元組、`Resize` 回傳 `nil`，且 `Close` 後再次 `Read` 回傳 `io.EOF`、再次 `Write` 回傳錯誤

#### Scenario: OSCommandTerminal 啟動 PTY 並支援讀寫與合法尺寸調整
- **WHEN** 以有效指令建立 `NewOSCommandTerminal(cmd)` 並呼叫 `Resize(24, 80)`、`Write`、`Read` 與 `Close`
- **THEN** 子程序於 PTY 中執行且環境包含 `TERM=xterm-kitty`，`Resize` 成功更新視窗尺寸，資料可透過 PTY 讀寫，且 `Close` 釋放資源

#### Scenario: OSCommandTerminal 拒絕非法或超出範圍的視窗尺寸
- **WHEN** 對 `OSCommandTerminal` 呼叫 `Resize` 並傳入小於等於 0 或超過 16 位元無號整數上限（65535）的 `rows` 或 `cols`
- **THEN** `Resize` 回傳明確錯誤而不執行溢位轉型或底層系統呼叫
