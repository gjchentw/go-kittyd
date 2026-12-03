# Proposal

## Why

`go-kittyd` v0.2.0 內嵌的前端產物（`frontend/dist/assets/index-DVSt1fku.js`）因 `frontend/vite.config.js` 未指定 `build.target`（使用 Vite 6 預設 `ESBUILD_MODULES_TARGET` 含 `es2020`），且鎖檔使用含已知缺陷（`evanw/esbuild#4508`）的 `esbuild 0.25.12`，導致 `@xterm/xterm@6.0.0` 的 `InputHandler.requestMode` 在降級 `||=` 並 minify 時被誤刪區域變數宣告（產出 `(void 0||(i={}))`）。任何送出 DECRQM 模式查詢（`CSI ? Ps $ p`，例如 Bubble Tea v2 / `ultraviolet` 啟動即送出的 `ESC[?2026$p ESC[?2027$p`）的後端在瀏覽器嚴格 ESM 模式下都會立刻拋出 `ReferenceError` 並永久凍結 `WriteBuffer`，造成網頁終端畫面完全空白。

## What Changes

- **升級前端建置工具鏈**（`frontend/package.json`、`frontend/package-lock.json`）：將 `vite` 升級至 `^7.3.8`（原生支援 `esbuild ^0.27.0 || ^0.28.0`），將鎖檔中的 `esbuild` 升級至 `>= 0.28.2`（包含 `evanw/esbuild#4508` 修正），無須使用 npm `overrides` 補丁亦無須跨大版遷移至 Vite 8。
- **明確設定 ES2022 建置目標**（`frontend/vite.config.js`）：加入 `build.target: 'es2022'`（與 `frontend/tsconfig.json` 一致），確保 `||=` 等現代語法不需降級，與新版 `esbuild` 構成雙重防護，並重新建置 `frontend/dist/` 內嵌產物（保留既有的 `Sarasa Fixed TC` WOFF2 字型分片）。
- **新增雙層迴歸防護測試**：
  - **Go 靜態防呆測試**（`frontend/embed_test.go`）：於既有內嵌資產測試中驗證內嵌 JS bundle 包含 `requestMode`，且 `requestMode` 函式體及全檔皆不存在 esbuild 降級未宣告賦值缺陷模式（例如 `void 0||(<id>={})`）。
  - **瀏覽器執行期冒煙測試**（`frontend/scripts/verify-decrqm.mjs` 或等價腳本）：以真實 Headless Chrome / Playwright 載入 `go-kittyd` 伺服器提供的內嵌前端，連線後送出 `ESC[?2026$p`、`ESC[?2027$p` 與後續畫面文字，驗證零 `ReferenceError` / `pageerror`、後端收到 DECRPM 回覆（`ESC[?2026;<n>$y`、`ESC[?2027;<n>$y`）且後續輸出正常渲染。

## Capabilities

### New Capabilities
<!-- 本次修復屬於既有 web-terminal-adapter 能力之補強，無新增獨立 capability -->

### Modified Capabilities
- `web-terminal-adapter`: 強化「瀏覽器終端引擎與 2:1 CJK 等寬字型呈現」需求，明定內嵌前端建置目標與嚴格 ESM 執行期對 DECRQM 模式查詢（`CSI ? Ps $ p`）之正確處理及 DECRPM 回覆行為，防止寫入佇列因編譯產物缺陷凍結。

## Impact

- **受影響檔案（`go-kittyd`）**：
  - `frontend/package.json`、`frontend/package-lock.json`
  - `frontend/vite.config.js`
  - `frontend/dist/index.html`、`frontend/dist/assets/*`（重新建置）
  - `frontend/embed_test.go`
  - `frontend/scripts/verify-decrqm.mjs`（可重複執行之瀏覽器 DECRQM 迴歸驗證腳本）
- **對外 Go API**：無破壞性變更（維持 `Terminal`、`SessionFactory`、`Config`、`IKittyd` 與 `Features` 契約不變，且下游 Go 消費端仍維持零 Node.js 建置門檻）。
- **下游發版順序**：先完成 `go-kittyd` 驗證、歸檔並發佈 `v0.2.1`，再於 `go-qkmj` 升級 `go.mod` 相依至 `v0.2.1`（不提交任何 `replace` 指令）。
