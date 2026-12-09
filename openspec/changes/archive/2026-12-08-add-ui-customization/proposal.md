# Proposal: 瀏覽器終端 UI 客製化與固定格線雙階段縮放（`v0.3.0`）

## Why

目前 `go-kittyd` 內嵌前端（`frontend/index.html` 與 `frontend/src/main.ts`）將瀏覽器視窗標題（`Kittyd Terminal`）、背景／前景色、字型大小（`16px`）、WebSocket 路徑（`/ws`）、斷線提示訊息與版面模式（永遠使用 `FitAddon` 動態改變 `cols×rows`）全部寫死。這造成兩類下游痛點：
1. 下游應用（例如 `go-qkmj` 等固定 `80×24` 格線的傳統 TUI 遊戲或 BBS 系統）在 1080p／4K 寬螢幕開啟時，終端只以 16px 小字佔據局部區域、標題仍顯示 `Kittyd Terminal`，且在手機或窄視窗下可能因最小字級限制而裁切畫面。
2. 下游若掛載自訂根路由 `/` 提供入口頁（而非重導 `/dist/`），目前只能手動讀取 `frontend.GetFileSystem().Open("/index.html")`，無法以零 Node.js 建置的方式套用伺服器端 UI 客製化設定。

## What Changes

1. **新增強型別 Go UI 組態（`pkg/kittyd`）**：
   - 於 `kittyd.Config` 新增零值相容的 `UI UIConfig` 欄位，提供以下均衡且安全的客製選項：
     - 視窗中繼資料：`Title`、`Lang`、`Favicon`
     - 格線與縮放：`Cols`、`Rows`、`ScaleMode`（`ScaleFit` / `ScaleMaximize` / `ScaleFixed`）、`ScaleRatio`、`FontSize`、`MinFontSize`、`MaxFontSize`
     - 字型與色彩主題：`FontFamily`、`LineHeight`、`Theme`（背景、前景、游標、選取反白與可選 ANSI 16 色盤）、`CursorStyle`、`CursorBlink`
     - 連線與終端行為：`WSPath`、`CloseMessage`、`Scrollback`、`Renderer`（`auto` / `webgl` / `dom`）
   - 嚴格驗證與跳脫所有注入內容（`html.EscapeString`、CSS 色碼白名單檢核、禁止 `javascript:`/`vbscript:` Favicon、`encoding/json` 預設轉義 `<`/`>`/`&` 防止 `</script>` XSS 逃逸）。
2. **伺服器端 HTML 注入與下游根路由入口（零閃爍、零 Node 重建）**：
   - 新增 `Config.RenderIndexHTML() ([]byte, error)` 與 `Config.HandleIndex(c *gin.Context)`（不破壞既有 `IKittyd` 介面契約），於初始化階段一次渲染包含客製 `<title>`、`<html lang>`、`<link rel="icon">`、背景色與 `<script id="kittyd-config" type="application/json">` 之 `index.html`。
   - `HandleDist` 於回應 `/` 與 `/index.html` 時自動回傳已注入組態的 HTML。
3. **瀏覽器前端雙階段縮放引擎與小螢幕完整顯示保底（`frontend/`）**：
   - 維持純淨無干擾全螢幕終端（零常駐工具列、不攔截終端熱鍵），讀取 `#kittyd-config` 並支援可選 `?scale=<float>` URL 檢視倍率微調（安全夾限且不破壞伺服器固定格線邊界）。
   - 當 `Cols > 0 && Rows > 0` 時，鎖定邏輯格線於 `Cols×Rows`（預設採用 `ScaleMaximize` 置中撐滿視窗），於桌面／筆電透過動態計算原生整數 `fontSize` 維持 HiDPI 銳利字體與框線；於窄視窗／手機直式等小螢幕觸及 `MinFontSize` 或瀏覽器最小字級下限時，自動啟用**僅縮小（downscale-only）** CSS `transform: scale(...)` 保底，確保永遠完整顯示全部 `Cols×Rows` 格零裁切。
   - 重新建置並內嵌 `frontend/dist/`（維持 ES2022 目標與 `verify:decrqm` 防回歸檢查）。

## Capabilities

### New Capabilities

### Modified Capabilities
- `web-terminal-adapter`: 新增 `Config.UI` 客製化組態、伺服器端安全 HTML 注入（`RenderIndexHTML` / `HandleIndex` 與 `HandleDist` 同步輸出），以及固定格線 `Cols×Rows` 雙階段縮放與小螢幕完整顯示保底行為。

## Impact

- **受影響程式碼**：
  - `pkg/kittyd/ui.go`（新增）、`pkg/kittyd/server.go`、`pkg/kittyd/kittyd.go` 及對應單元／HTTP 測試
  - `frontend/index.html`、`frontend/src/main.ts`、`frontend/src/layout.ts`（純函式縮放計算模組，便於 Node 測試）、`frontend/dist/*`（預編譯內嵌產物）
- **版本與相容性**：零值 `Config{}` 行為與 `v0.2.2` 完全相容，不破壞既有 `IKittyd` 介面；新增公開型別與方法，規劃作為 `v0.3.0` 次版本發布，供下游 `go-qkmj` 升級串接。
