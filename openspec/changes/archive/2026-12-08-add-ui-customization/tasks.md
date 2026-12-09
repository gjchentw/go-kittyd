# Tasks: 瀏覽器終端 UI 客製化與固定格線雙階段縮放（`v0.3.0`）

## 1. Go 端強型別 UI 組態與安全 HTML 注入（`pkg/kittyd`）

- [x] 1.1 以 TDD 新增 `pkg/kittyd/ui.go` 與 `pkg/kittyd/ui_test.go`：定義 `ScaleMode`（`ScaleFit`/`ScaleMaximize`/`ScaleFixed`）、`CursorStyle`、`RendererMode`、`Theme`（背景、前景、游標、選取反白與可選 ANSI 16 色）與 `UIConfig`，於 `Config` 新增 `UI UIConfig`；實作零值正規化、CSS 色碼／Favicon／WSPath 白名單防禦、`Config.RenderIndexHTML() ([]byte, error)` 與 `Config.HandleIndex(c *gin.Context)`；撰寫零值相容、完整客製注入、XSS 跳脫（`</script>`、`javascript:`、非法 CSS 背景）與錯誤邊界測試並通過 `go test -race -count=1 ./...`
- [x] 1.2 更新 `pkg/kittyd/server.go` 與 `pkg/kittyd/kittyd.go`：於 `New(cfg)` 預渲染並快取注入後之 `index.html`，讓 `HandleDist` 對 `/` 與 `/index.html` 回傳一致客製內容（自訂 `Dist` 無 `index.html` 時維持原 `http.FileServer` 回退行為）；於 `pkg/kittyd/server_test.go`／`kittyd_test.go` 補齊 `/dist/`、`/dist/index.html`、`HandleIndex` 與自訂 `Dist` 測試並通過 `go test -race -count=1 ./...`

## 2. 瀏覽器前端純淨佈局、雙階段縮放引擎與內嵌產物建置（`frontend/`）

- [x] 2.1 以 TDD 新增純數學縮放模組 `frontend/src/layout.ts` 與 Node 單元測試 `frontend/scripts/test-layout.mjs`：實作 `parseScaleQuery`（安全夾限 `[0.25, 2.0]`）與 `computeFixedGridLayout`（`maximize` 動態原生整數 `fontSize`、`fixed` 倍率字級，以及任一模式於手機直式／窄視窗觸及下限時自動啟動僅縮小 `cssScale <= 1` 保底完整顯示全部 `Cols×Rows` 格），並驗證 1920×960、1280×620、640×480、390×844、320×480 與極端 `?scale=` 案例全數通過
- [x] 2.2 更新 `frontend/index.html` 與 `frontend/src/main.ts`：建立 `#stage > #terminal-wrap > #terminal` 純淨置中全螢幕結構（`100dvh` 支援行動視窗、零常駐工具列、不攔截終端熱鍵），讀取 `#kittyd-config` 套用 `Title`、`Theme`、`FontFamily`、`FontSize`、`LineHeight`、`CursorStyle`、`CursorBlink`、`Scrollback`、`Renderer`、`WSPath` 與 `CloseMessage`，整合 `ResizeObserver`/`visualViewport`/`document.fonts` 二次實測校正與僅縮小保底，固定格線於 `socket.onopen` 回報鎖定之 `Cols×Rows`
- [x] 2.3 於 `frontend/` 執行 `npm run build`（`tsc --noEmit && vite build`）、`npm run verify:decrqm` 與 `node scripts/test-layout.mjs`，更新內嵌產物 `frontend/dist/` 並確保 `frontend/embed_test.go`（零外部 CDN、無 `esbuild` `requestMode` 降級缺陷）與完整品質閘門 `make check`、`make coverage-check`、`GOWORK=off make check`、`openspec validate add-ui-customization --strict` 全數通過

## Workflow follow-up

- 完成所有任務並通過五軸 `code-review-and-quality` 審查（清零 Critical / High 項目）後，同步主規格、封存變更並發布 `go-kittyd v0.3.0` 供下游 `go-qkmj` 升級。
