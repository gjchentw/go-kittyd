# Proposal

## Why

`go-kittyd` 目前內嵌的前端仍停留在 `ghostty-web@0.4.0`（2025-12 釋出後維護放緩），在實務上存在 Unicode 框線字元縫隙（`#126`）、cell 寬度浮點偏移（`#207`）、CJK IME 輸入異常（`#97`/`#119`）、缺少正式自適應 `FitAddon` 以及高負載 WASM memory corruption（`#141`/`#210`）等未解問題，無法支撐下游繁體中文 TUI 應用（如採用 Charm v2 的 `go-qkmj`）；此外，後端 `upgrader.CheckOrigin` 目前無條件放行所有來源（`return true`），未符合可組態同源防護的安全基線。因此需要將內嵌前端升級為實測驗證過的高清晰度 **`@xterm/xterm` v6 + 內嵌 `Sarasa Fixed TC`（`unicode-range` 分片 WOFF2）**，並同步補齊後端可組態 `Config.CheckOrigin` 安全機制。

## What Changes

- **內嵌前端引擎升級為 `@xterm/xterm` v6**：
  - 移除 `ghostty-web@0.4.0`，改用 `@xterm/xterm` v6 搭配 `@xterm/addon-fit`、`@xterm/addon-unicode11` 與 `@xterm/addon-webgl`（不支援 WebGL 時自動退回 DOM renderer）。
  - 啟用 `customGlyphs: true`（幾何繪製 Unicode 框線／方塊字元，零縫隙）、`rescaleOverlappingGlyphs: true` 與 `lineHeight: 1.0`，並在連線開啟與視窗尺寸變化時透過 `FitAddon` 自動同步發送既有 `{"type":"resize","rows":N,"cols":M}` 控制訊息。
  - 維持既有 WebSocket 二進位／文字協定不變，無需變動任何後端終端實作。
- **內嵌嚴格 2:1 繁體中文等寬 WebFont（`Sarasa Fixed TC`）**：
  - 透過建置期切分腳本（`cn-font-split`）將 `Sarasa Fixed TC`（OFL-1.1，Regular 400 + Bold 700）預切為 `unicode-range` WOFF2 分片並隨 `frontend/dist/` 一起以 `go:embed` 內嵌，維持下游 Go 消費端零 Node.js、零外部 CDN 離線可用。
  - 前端啟動時先等待字型就緒（`document.fonts.load` / `document.fonts.ready`）再初始化終端量測 cell 寬度，並於後續分片載入完成（`loadingdone`）時呼叫 `term.clearTextureAtlas()` 重繪 WebGL 字元圖集。
- **可組態 WebSocket Origin 檢查（安全預設強化）**：
  - 於 `kittyd.Config` 新增可選欄位 `CheckOrigin func(r *http.Request) bool`。
  - **預設行為強化（安全基線變更）**：當 `Config.CheckOrigin` 為 `nil` 時，預設改採同源檢查（允許無 `Origin` 標頭的非瀏覽器用戶端，或 `Origin` host 與請求 `Host` 相符的同源瀏覽器請求；跨來源請求回傳 HTTP `403 Forbidden`），取代原先無條件 `return true`；需要跨來源掛載的服務可明確設定 `Config.CheckOrigin` 白名單函式。

## Capabilities

### New Capabilities

<!-- go-kittyd 維持單一核心能力 `web-terminal-adapter`，不新增額外能力。 -->

### Modified Capabilities

- `web-terminal-adapter`: 更新內嵌前端資產供應規格（納入 `@xterm/xterm` v6、自動適應尺寸與內嵌嚴格 2:1 繁體中文等寬 WebFont 離線載入機制），並新增 WebSocket 升級來源（Origin）可組態驗證與預設同源防護需求。

## Impact

- 規格文件：於 `openspec/changes/upgrade-xterm-webfont-and-origin-check/specs/web-terminal-adapter/spec.md` 以 delta 更新既有主規格 `openspec/specs/web-terminal-adapter/spec.md`。
- Go 後端程式碼：`pkg/kittyd/server.go`（`Config.CheckOrigin` 與 per-request `websocket.Upgrader`、移除全域 `upgrader` 允許全部來源）、`pkg/kittyd/websocket_test.go`、`frontend/embed.go`（註解與靜態資源驗證）、`frontend/embed_test.go`。
- 前端程式碼與建置產物：`frontend/package.json`、`frontend/package-lock.json`、`frontend/index.html`、`frontend/src/main.ts`、字型切分腳本與預編譯 `frontend/dist/*`（含 `Sarasa Fixed TC` WOFF2 `unicode-range` 分片與 OFL-1.1 授權檔）。
- API 與相容性：
  - Go 編譯期完全向後相容（`Config` 僅新增可選欄位 `CheckOrigin`，既有 struct literal 無需修改）。
  - 執行期預設 Origin 檢查由「全部放行」強化為「同源檢查」；同源網頁（`/dist/` → `/ws`）與非瀏覽器 WebSocket 用戶端不受影響，跨來源部署需明確設定 `Config.CheckOrigin`。
  - `go:embed` 預編譯資產因內嵌 `Sarasa Fixed TC`（Regular + Bold）`unicode-range` WOFF2 分片，會增加 Go 伺服器執行檔約 10–12 MB，但瀏覽器端首屏僅按需下載約 200–400 KB，且完全無需外部 CDN。
