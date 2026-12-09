# Design: 瀏覽器終端 UI 客製化與固定格線雙階段縮放

## Context

`go-kittyd` 透過 `go:embed` 內嵌預編譯的 `@xterm/xterm` v6 與離線 `Sarasa Fixed TC` 字型分片，確保下游 Go 消費端無須安裝 Node.js 即可建置執行。現有 [frontend/index.html](file:///home/antigravity/gjchentw/go-kittyd/frontend/index.html) 與 [frontend/src/main.ts](file:///home/antigravity/gjchentw/go-kittyd/frontend/src/main.ts) 將標題、字體、色彩、版面模式與 WebSocket 路徑全部寫死，且下游（如 `go-qkmj`）經常於自訂根路由 `GET /` 直接回傳入口 HTML。

本設計針對 Go 1.24.0（`go-kittyd` `go.mod` 版本）與 ES2022 Vite 7 前端，在維持零 Node.js 下游建置門檻、零破壞既有 `IKittyd` 介面與零值相容前提下，導入完整且安全的 UI 客製化機制。

## Goals / Non-Goals

**Goals:**
- 下游僅需設定 `kittyd.Config.UI` 即可自訂瀏覽器標題、語系、Favicon、固定格線 `Cols×Rows`、縮放模式（`fit` / `maximize` / `fixed`）、縮放比例、字級上下限、字型、色彩主題（含可選 ANSI 16 色）、游標樣式、捲動緩衝、`Renderer`、`WSPath` 與斷線提示。
- 伺服器端 HTML 注入確保瀏覽器第一時間即顯示正確 `<title>` 與背景色，無閃爍、無額外 HTTP RTT，並對所有注入欄位實施嚴格 XSS 防護。
- 提供 `Config.RenderIndexHTML()` 與 `Config.HandleIndex(c)`，讓掛載自訂根路由 `/` 的下游與內建 `/dist/` 共享完全一致的渲染結果。
- 固定格線（`Cols > 0 && Rows > 0`）於桌機／筆電採用**動態計算原生整數 `fontSize`** 保持 HiDPI 銳利字型與框線；於窄視窗或手機直式觸及字級下限時自動啟動**僅縮小（downscale-only）** CSS `transform: scale(...)`，保證任何螢幕尺寸永遠完整顯示全部 `Cols×Rows` 格。
- 維持純淨無干擾全螢幕終端（零常駐工具列、不攔截終端熱鍵），並支援安全夾限的 `?scale=<float>` 檢視倍率微調。

**Non-Goals:**
- 不提供 `CustomCSS` 或原始 `<head>` HTML 注入，以避免擴大 XSS 攻擊面。
- 不新增常駐工具列、側邊欄、或瀏覽器攔截 `Ctrl +/-` 熱鍵（避免干擾 TUI 應用按鍵）。
- 不於 `IKittyd` 介面強加新方法，避免破壞既有外部實作或 mock。

## Decisions

### 1. 強型別 Go API 結構（`pkg/kittyd/ui.go`）

```go
type ScaleMode string
const (
    ScaleFit      ScaleMode = "fit"
    ScaleMaximize ScaleMode = "maximize"
    ScaleFixed    ScaleMode = "fixed"
)

type CursorStyle string
const (
    CursorBlock     CursorStyle = "block"
    CursorUnderline CursorStyle = "underline"
    CursorBar       CursorStyle = "bar"
)

type RendererMode string
const (
    RendererAuto  RendererMode = "auto"
    RendererWebGL RendererMode = "webgl"
    RendererDOM   RendererMode = "dom"
)
```

- `Theme` 結構欄位名稱對應 xterm.js `ITheme` JSON 鍵（`background`、`foreground`、`cursor`、`cursorAccent`、`selectionBackground`、`selectionForeground` 及 16 個 ANSI 標準與亮色鍵），全採 `omitempty` 保持最小 JSON 負載。
- `UIConfig` 零值規則（`resolveUI()`）：
  - `Title`: `""` → `"Kittyd Terminal"`
  - `Lang`: `""` → `"zh-Hant"`
  - `Favicon`: `""` → `"data:,"`（驗證 scheme 僅允許 `data:`、`http:`、`https:` 或相對路徑 `/`、`./`；非法如 `javascript:` 退回 `"data:,"`）
  - `Cols` / `Rows`：僅當兩者皆 `> 0` 時啟用固定格線模式（上限 `500×500` 防資源濫用；單側 `<= 0` 或非正值退回動態 `fit`）
  - `ScaleMode`：未指定時，固定格線預設 `ScaleMaximize`，動態格線預設 `ScaleFit`；非法值退回對應預設
  - `ScaleRatio`：未指定或 `<= 0` 預設 `1.0`；`ScaleMaximize` 模式夾限於 `[0.1, 1.0]`，`ScaleFixed` 模式夾限於 `[0.25, 4.0]`
  - `FontSize`：`<= 0` 預設 `16`（夾限 `[6, 128]`）
  - `MinFontSize`：`<= 0` 預設 `10`（夾限 `[6, 64]`）
  - `MaxFontSize`：`<= 0` 表示無上限（上限保護 `128`）；若小於 `MinFontSize` 則對齊 `MinFontSize`
  - `FontFamily`：`""` → `"'Sarasa Fixed TC', monospace"`
  - `LineHeight`：`<= 0` 預設 `1.0`（夾限 `[0.8, 2.0]`）
  - `Theme.Background`：`""` → `"#1a1b26"`；`Theme.Foreground`：`""` → `"#a9b1d6"`
  - `CursorStyle`：未指定或非法值退回 `CursorBlock`
  - `CursorBlink`：`*bool`（`nil` 不輸出，沿用 xterm 預設 `false`）
  - `WSPath`：`""` → `"/ws"`（若無前導 `/` 則補 `/`；不允許含協議或空白，非法退回 `"/ws"`）
  - `CloseMessage`：`""` → `"\r\nConnection closed.\r\n"`
  - `Scrollback`：`*int`（`nil` 沿用 xterm 預設 `1000`；`< 0` 歸 `0`；`0` 明確停用捲動緩衝）
  - `Renderer`：未指定或非法值退回 `RendererAuto`

### 2. 伺服器端 HTML 注入與 XSS 安全（零閃爍）

- `frontend/index.html` 預留清晰且可測試的標記：
  - `<html lang="zh-Hant">`
  - `<title>Kittyd Terminal</title>`
  - `<link rel="icon" href="data:," />`
  - `html, body { ... background-color: #1a1b26; ... }`
  - `<!--KITTYD_CONFIG-->`（或直接於 `</head>` 前插入 `<script id="kittyd-config" type="application/json">...</script>`）
- `Config.RenderIndexHTML() ([]byte, error)` 從 `cfg.Dist`（零值時為 `frontend.GetFileSystem()`）讀取 `/index.html`，執行安全替換：
  - `Lang`、`Title`、`Favicon` 皆經 `html.EscapeString` 跳脫；
  - `Theme.Background` 僅允許合法 CSS 顏色語法（hex `#rgb`/`#rrggbb`/`#rrggbbaa`、`rgb(...)`、`rgba(...)`、`hsl(...)`、`hsla(...)` 或純英文字母顏色名，嚴格正則白名單），否則退回 `#1a1b26`，絕不注入分號或括號破壞 `<style>`；
  - JSON 採用標準 `json.Marshal`（Go 預設將 `<`、`>`、`&` 編碼為 `\u003c`、`\u003e`、`\u0026`，並額外處理 `\u2028`/`\u2029`），杜絕 `</script>` 逃逸。
- `New(cfg)` 預先渲染並快取位元組切片；`HandleDist` 攔截 `filepath == "" || filepath == "/" || filepath == "/index.html"` 時直接回傳 `200 text/html; charset=utf-8` 渲染後內容，其餘靜態檔案維持 `http.FileServer`；同時暴露 `Config.HandleIndex(c *gin.Context)` 與 `Config.RenderIndexHTML()` 供下游於 `/` 直接使用。

### 3. 前端純淨佈局與雙階段縮放引擎（`frontend/src/layout.ts` + `main.ts`）

```text
DOM 結構：
<div id="stage">                  <!-- fixed/flex 100dvw x 100dvh, align-items/justify-content: center -->
  <div id="terminal-wrap">        <!-- transform-origin: center center; 只於小螢幕保底時套用 scale(<1) -->
    <div id="terminal"></div>     <!-- fit 模式為 100%x100%；固定格線模式依實際格數自動包覆 -->
  </div>
</div>
```

- 將所有純數學縮放與參數解析邏輯獨立抽至 `frontend/src/layout.ts`（無 DOM 依賴），使 Node.js 可直接對所有螢幕尺寸與邊界條件進行確定性單元測試：
  1. `parseScaleQuery(search: string): number | null`：解析 `?scale=<float>`，僅接受有限正數並夾限於 `[0.25, 2.0]`。
  2. `computeFixedGridLayout(input)`：
     - 輸入：`viewportWidth`, `viewportHeight`, `cols`, `rows`, `scaleMode`, `scaleRatio`, `queryScale`, `baseFontSize`, `minFontSize`, `maxFontSize`, `cellWidthPerPx`（實測 `cellWidth / fontSize`，預設 `0.5`）, `cellHeightPerPx`（實測 `cellHeight / fontSize`，預設 `lineHeight`）。
     - 若為 `maximize`：目標有效比例 `fill = clamp(scaleRatio * (queryScale ?? 1), 0.1, 1.0)`；計算 `idealFs = Math.floor(Math.min((vw * fill) / (cols * cellWPerPx), (vh * fill) / (rows * cellHPerPx)))`，再夾限於 `[minFontSize, maxFontSize]` 得到 `fontSize`。
     - 若為 `fixed`：`targetFs = Math.round(baseFontSize * scaleRatio * (queryScale ?? 1))`，再夾限於 `[minFontSize, maxFontSize]` 得到 `fontSize`。
     - 計算實際預估寬高 `estW = cols * cellWPerPx * fontSize`、`estH = rows * cellHPerPx * fontSize`。
     - **小螢幕保底（Universal Downscale-Only）**：若 `estW > vw || estH > vh`（或套用 `fontSize` 後實際量測之 `renderedW > vw || renderedH > vh`），計算 `cssScale = Math.min(vw / actualW, vh / actualH)`（嚴格 `<= 1.0`），套用於 `#terminal-wrap`；否則 `cssScale = 1`（`transform: none`），保證桌機與筆電 100% 原生清晰字體無模糊，小螢幕與手機直式 100% 完整顯示全部 `Cols×Rows` 格。
- 監聽事件：`ResizeObserver`（`#stage`）、`window.resize`、`window.visualViewport?.addEventListener('resize', ...)`（涵蓋行動瀏覽器虛擬鍵盤與網址列伸縮），以及 `document.fonts` `loadingdone`（字型分片就緒後更新圖集並重算一次版面）。
- WebSocket 路徑解析：依據 `config.wsPath`（預設 `"/ws"`）組合 `${protocol}//${window.location.host}${wsPath}`；固定格線模式在 `socket.onopen` 送出一次 `{type: "resize", rows: fixedRows, cols: fixedCols}`，視窗縮放時不送出非固定格線的 `resize`。

## Risks / Trade-offs

- **字型實際寬高比與理論 2:1 些微誤差**：不同作業系統的字型微調（hinting）或 fallback 字型可能讓 `cellWidth / fontSize` 略大於 `0.5`（例如 `0.505`）。緩解方式：初始化後讀取 xterm 實際量測的單格像素寬高（`_core._renderService.dimensions.css.cell` 或 `#terminal .xterm-screen` 實測寬高除以 `cols`/`rows`）進行二次校正，並以實測 DOM 尺寸做最終 downscale-only 保底檢查，絕不依賴猜測值。
- **自訂 `Config.Dist` 不含 `index.html`**：部分測試或呼叫端可能注入僅含自訂檔案的 `Config.Dist`。`HandleDist` 僅在成功讀取並渲染 `index.html` 時輸出注入結果；若 `index.html` 不存在則退回原 `http.FileServer` 處理（維持原有行為與既有測試相容）。
- **行動裝置 `100vh` 網址列遮擋**：使用 `100dvh`（搭配 `100vh` fallback）與 `visualViewport` 尺寸量測，避免手機瀏覽器底部網址列遮住最後一列（例如 `go-qkmj` 的第 24 列輸入列）。
