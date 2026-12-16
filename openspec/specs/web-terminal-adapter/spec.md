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

### Requirement: 內嵌前端靜態資產供應與零建置門檻
系統 MUST 預設透過 `go:embed` 內嵌預編譯瀏覽器終端資產（包含終端執行腳本、樣式與離線等寬 CJK WebFont `unicode-range` WOFF2 分片）並於 `GET /dist/*filepath` 提供服務，使下游 Go 消費端無需安裝 Node.js 亦無需依賴外部 CDN 即可建置執行；同時 MUST 允許透過 `Config.Dist` 注入自訂 `http.FileSystem` 取代內嵌資產。

#### Scenario: 預設設定直接供應內嵌前端資產
- **WHEN** 使用預設組態啟動並向 `GET /dist/` 或 `GET /dist/index.html` 發送請求
- **THEN** 系統以 HTTP `200 OK` 回傳內嵌的前端入口 HTML 內容

#### Scenario: 預設設定離線供應內嵌字型分片且零外部 CDN 相依
- **WHEN** 使用預設組態啟動並請求內嵌入口頁所參照之腳本、樣式與字型分片資源
- **THEN** 所有資產皆可由 `GET /dist/*filepath` 以 HTTP `200 OK` 回傳，且無任何對外部字型 CDN 的參照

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

### Requirement: 瀏覽器終端引擎與 2:1 CJK 等寬字型呈現
系統內嵌的預設瀏覽器前端 MUST 使用 `@xterm/xterm` v6（搭配 `FitAddon`、`Unicode11Addon`、`WebglAddon` 自動退回 DOM、`customGlyphs`、`rescaleOverlappingGlyphs` 與 `lineHeight: 1.0`）與內嵌嚴格 2:1 繁體中文等寬字型（`Sarasa Fixed TC` Regular 與 Bold `unicode-range` WOFF2 分片）；前端建置 MUST 明確指定 `ES2022` 目標並使用修正邏輯賦值降級缺陷之建置工具鏈，確保嚴格 ESM 執行期處理 DECRQM 模式查詢（`CSI ? Ps $ p`）時不拋 `ReferenceError` 且正常回覆 DECRPM，不凍結寫入佇列；啟動時 MUST 等待字型就緒、於分片載入時更新圖集，並於連線就緒及尺寸變更時送出 JSON `resize`。

#### Scenario: 字型就緒後初始化終端並維持 2:1 等寬對齊
- **WHEN** 瀏覽器開啟 `/dist/` 載入預設終端頁面
- **THEN** 前端等待 `Sarasa Fixed TC` 字型就緒後才開啟終端、套用 Unicode 11 寬度與 `customGlyphs` 框線繪製，且後續按需載入的字型分片觸發 `clearTextureAtlas()` 重繪

#### Scenario: 連線開啟與視窗縮放自動同步終端尺寸
- **WHEN** WebSocket 連線開啟或瀏覽器視窗尺寸改變
- **THEN** 前端透過 `FitAddon` 重新計算行列數並經由 Text 訊息送出 `{"type":"resize","rows":<rows>,"cols":<cols>}` 通知後端

#### Scenario: WebGL 不可用時自動降級至 DOM 渲染
- **WHEN** 用戶端瀏覽器環境不支援 WebGL2 或 WebGL context 遺失
- **THEN** 前端自動退回 `@xterm/xterm` 預設 DOM 渲染器，終端串流、中文輸入與縮放功能維持正常運作

#### Scenario: 處理 DECRQM 模式查詢不拋例外並正常回覆 DECRPM
- **WHEN** 後端於 WebSocket 建立後立即送出 DECRQM 私人模式查詢（例如 `ESC[?2026$p`、`ESC[?2027$p`）及後續終端畫面資料
- **THEN** 瀏覽器嚴格 ESM 環境下 `InputHandler.requestMode` 不拋出 `ReferenceError` 或任何未捕獲例外，終端透過 WebSocket 回覆對應 DECRPM（`ESC[?2026;<n>$y`、`ESC[?2027;<n>$y`），且 `WriteBuffer` 持續正常解析並渲染後續畫面資料

#### Scenario: 內嵌前端建置產物不含未宣告變數降級缺陷
- **WHEN** 系統驗證內嵌於 `go:embed` 之預編譯 JavaScript bundle
- **THEN** bundle 內的 `requestMode` 方法存在且不含 esbuild 降級邏輯賦值遺失宣告之缺陷模式（`void 0||(<id>={})`）

### Requirement: WebSocket 來源（Origin）可組態驗證與預設同源防護
系統 MUST 於 `Config` 提供可選的 `CheckOrigin func(r *http.Request) bool` 欄位以控制 `GET /ws` 的來源檢查；當 `Config.CheckOrigin` 為 `nil` 時，系統 MUST 預設執行同源檢查（允許缺少 `Origin` 標頭的非瀏覽器請求，或 `Origin` 主機與請求 `Host` 相符的同源請求，拒絕跨來源請求並回應 HTTP `403 Forbidden`）；當設定自訂 `Config.CheckOrigin` 時，系統 MUST 依該函式回傳值決定是否允許升級。

#### Scenario: 預設同源檢查放行同源瀏覽器與無 Origin 非瀏覽器請求
- **WHEN** `Config.CheckOrigin` 為 `nil`，用戶端分別以無 `Origin` 標頭或 `Origin` 主機與請求 `Host` 相符的標頭請求升級 `GET /ws`
- **THEN** 系統允許 WebSocket 升級並建立終端工作階段

#### Scenario: 預設同源檢查拒絕跨來源 WebSocket 升級請求
- **WHEN** `Config.CheckOrigin` 為 `nil`，用戶端攜帶與請求 `Host` 不同的 `Origin` 標頭（例如 `https://evil.example`）請求升級 `GET /ws`
- **THEN** 系統拒絕升級、回應 HTTP `403 Forbidden`，且不呼叫 `SessionFactory`

#### Scenario: 自訂 CheckOrigin 覆寫預設來源檢查策略
- **WHEN** 呼叫端設定 `Config.CheckOrigin` 僅放行特定白名單來源（例如 `https://app.example`）
- **THEN** 來自 `https://app.example` 的升級請求成功建立連線，而其他來源請求被拒絕並回應 HTTP `403 Forbidden`

### Requirement: 瀏覽器終端 UI 伺服器端組態注入與下游入口
系統 MUST 於 `Config.UI`（`UIConfig`）提供下游可客製之瀏覽器終端組態，包含 `Title`、`Lang`、`Favicon`、`Cols`、`Rows`、`ScaleMode`、`ScaleRatio`、`FontSize`、`MinFontSize`、`MaxFontSize`、`FontFamily`、`LineHeight`、`Theme`、`CursorStyle`、`CursorBlink`、`WSPath`、`CloseMessage`、`Scrollback` 與 `Renderer`；零值維持既有預設行為。系統 MUST 提供 `Config.RenderIndexHTML()` 與 `Config.HandleIndex`，並於 `HandleDist` 回應 `/` 與 `/index.html` 時同步注入跳脫後之標題、背景色與 JSON 設定區塊，防止 XSS。

#### Scenario: 自訂 UI 組態於 /dist/ 與 HandleIndex 零閃爍一致輸出
- **WHEN** 呼叫端設定 `Config.UI`（例如 `Title: "go-qkmj"`、`Cols: 80`、`Rows: 24`、`Theme.Background: "#000000"`、`CloseMessage: "\r\n連線已關閉。\r\n"`）並分別請求 `GET /dist/` 與下游掛載之 `HandleIndex`
- **THEN** 兩者皆回傳 HTTP `200 OK`（`text/html; charset=utf-8`），HTML 包含 `<title>go-qkmj</title>`、`background-color: #000000` 及含完整組態之 `<script id="kittyd-config" type="application/json">`，無需下游重建前端資產

#### Scenario: 惡意或非法 UI 欄位輸入遭到安全跳脫與降級防護
- **WHEN** 呼叫端傳入含 `</script><img src=x onerror=1>` 之 `Title`、含 `javascript:alert(1)` 之 `Favicon` 與含 `red; } body { display:none` 之 `Theme.Background`
- **THEN** 輸出 HTML 正確轉義 `<title>` 與 JSON 內之 `<`/`>`/`&` 防止 `</script>` 逃逸，非法 `Favicon` 退回 `data:,`，非法背景色退回預設 `#1a1b26`

#### Scenario: 零值 UIConfig 完全維持既有預設行為
- **WHEN** 呼叫 `New(Config{})` 並取得入口 HTML
- **THEN** HTML 維持 `<title>Kittyd Terminal</title>`、背景色 `#1a1b26`、動態 `fit` 模式、`FontSize: 16`、`WSPath: "/ws"` 與英文斷線提示

### Requirement: 固定格線雙階段縮放與小螢幕完整顯示保底
當 `Config.UI` 指定固定格線（`Cols > 0` 且 `Rows > 0`）時，前端 MUST 鎖定終端邏輯格線於 `Cols×Rows`（預設採用 `ScaleMaximize` 置中撐滿視窗，亦可設為 `ScaleFixed`），於 WebSocket 開啟時回報該固定尺寸，且維持純淨全螢幕無常駐工具列；大／中螢幕透過動態原生整數 `fontSize` 維持銳利呈現，當視窗小於字級下限時 MUST 自動套用僅縮小（`scale <= 1`）CSS 等比縮放，確保小螢幕瀏覽器永遠完整顯示全部 `Cols×Rows` 格；並支援經夾限之 `?scale=<float>` 本地檢視微調。

#### Scenario: 桌面與筆電視窗以原生整數 fontSize 銳利最大化顯示 80×24
- **WHEN** 設定 `Cols=80`、`Rows=24`、`ScaleMode=maximize`、`ScaleRatio=0.98`、`MinFontSize=10`、`MaxFontSize=48`，於 1920×960 與 1280×620 視窗計算版面
- **THEN** 前端維持 `80×24` 格線、不套用 CSS 放大（`cssScale === 1`），並分別計算出貼合視窗且不溢出之原生整數 `fontSize` 置中呈現

#### Scenario: 手機直式或極窄視窗自動啟動僅縮小保底完整顯示全部 80×24
- **WHEN** 設定 `Cols=80`、`Rows=24`、`ScaleMode=maximize`、`MinFontSize=10`，於寬度 390px 之手機直式視窗或 320×480 極窄視窗呈現
- **THEN** 字級維持不低於 `MinFontSize`，同時自動套用小於 1 之 CSS 等比縮小倍率（`cssScale < 1`），使全部 `80×24` 格完整容納於可視視窗內且不發生水平或垂直裁切

#### Scenario: 固定倍率模式與 URL ?scale 參數遵守安全邊界與小螢幕保底
- **WHEN** 設定 `Cols=80`、`Rows=24`、`ScaleMode=fixed`、`FontSize=16`、`ScaleRatio=1.25`，或瀏覽器網址帶有 `?scale=0.9` 與極端值 `?scale=99`
- **THEN** `fixed` 模式以基準倍率決定目標字級、`?scale` 僅於安全夾限內微調檢視倍率而不改變固定格線 `80×24`，且視窗縮小時仍套用僅縮小保底避免畫面裁切

### Requirement: WebSocket Subprotocol 可組態協商回應
系統 MUST 於 `Config` 提供可選的 `Subprotocols []string` 欄位；於 `HandleWebsocket` 執行 WebSocket 升級時，系統 SHALL 將 `Config.Subprotocols` 傳遞至 `websocket.Upgrader.Subprotocols`，依 RFC 6455 §4.1 與客戶端請求標頭 `Sec-WebSocket-Protocol` 協商並於 HTTP `101 Switching Protocols` 回應中回傳相符之 subprotocol；當 `Config.Subprotocols` 為空值或無匹配項目時，系統 MUST NOT 回傳 `Sec-WebSocket-Protocol` 標頭，維持既有升級行為。

#### Scenario: 客戶端請求 telnet subprotocol 且伺服器啟用協商時正確回應
- **WHEN** `Config.Subprotocols` 設定為 `[]string{"telnet"}`，且用戶端以 `Sec-WebSocket-Protocol: telnet`（或包含 `telnet` 的逗號分隔清單）請求升級 `GET /ws`
- **THEN** 伺服器回傳 HTTP `101 Switching Protocols`，且回應標頭包含 `Sec-WebSocket-Protocol: telnet`，終端工作階段正常建立

#### Scenario: 未設定 Subprotocols 或無匹配項目時不回傳該標頭
- **WHEN** `Config.Subprotocols` 為 `nil`/空切片，或用戶端請求的 `Sec-WebSocket-Protocol` 均不在 `Config.Subprotocols` 清單內
- **THEN** 伺服器仍正常完成 WebSocket 升級（HTTP `101 Switching Protocols`），且回應標頭不包含 `Sec-WebSocket-Protocol`

### Requirement: 透過 SessionInfo 將協商後之 WebSocket Subprotocol 傳遞給工作階段工廠
系統 MUST 於 `pkg/kittyd` 提供 `SessionInfo` 結構（至少包含 `Subprotocol string`）與可選工廠函式 `Config.SessionFactoryWithInfo func(info SessionInfo) (Terminal, error)`。於 `HandleWebsocket` 完成 WebSocket 升級後，若 `Config.SessionFactoryWithInfo != nil`，系統 SHALL 呼叫該工廠並傳入 `SessionInfo{Subprotocol: conn.Subprotocol()}`；若為 `nil` 則退回呼叫既有 `Config.SessionFactory()`；兩者皆為 `nil` 時 MUST 安全記錄錯誤並關閉連線而不引發 panic。

#### Scenario: 協商 telnet subprotocol 時將結果傳入 SessionFactoryWithInfo
- **WHEN** `Config.Subprotocols` 設為 `[]string{"telnet"}` 且設定 `Config.SessionFactoryWithInfo`，用戶端分別以 `Sec-WebSocket-Protocol: telnet` 與未帶 `Sec-WebSocket-Protocol` 升級 `GET /ws`
- **THEN** 帶 `telnet` 的連線呼叫 `SessionFactoryWithInfo` 收到 `SessionInfo{Subprotocol: "telnet"}`，未帶標頭的連線收到 `SessionInfo{Subprotocol: ""}`，且兩者均正常完成雙向串流

#### Scenario: 同時設定兩種工廠時優先使用 SessionFactoryWithInfo 且單獨設定舊工廠完全相容
- **WHEN** 測試一同時提供 `SessionFactoryWithInfo` 與 `SessionFactory`；測試二僅提供舊有 `SessionFactory`；測試三兩者皆為 `nil` 直接呼叫 `HandleWebsocket`
- **THEN** 測試一僅呼叫 `SessionFactoryWithInfo`；測試二照常呼叫 `SessionFactory`；測試三記錄錯誤並安全關閉連線且不發生 panic
