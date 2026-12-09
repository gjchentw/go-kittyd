# web-terminal-adapter Spec Delta

## ADDED Requirements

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
