# Tasks

## 1. 後端可組態 `Config.CheckOrigin` 與預設同源防護（Go TDD）

- [x] 1.1 以 TDD 在 `pkg/kittyd/websocket_test.go` 新增 WebSocket 來源驗證測試，涵蓋預設 `CheckOrigin == nil` 放行無 `Origin` 請求與同源請求、拒絕跨來源請求並回傳 `403 Forbidden`（且不呼叫 `SessionFactory`），以及自訂 `Config.CheckOrigin` 白名單放行與拒絕情境，先確認跨來源預設測試失敗（RED）
- [x] 1.2 在 `pkg/kittyd/server.go` 的 `Config` 新增 `CheckOrigin func(r *http.Request) bool`，移除全域 allow-all `upgrader` 改於 `HandleWebsocket` 建立 `websocket.Upgrader{CheckOrigin: cfg.CheckOrigin}`，執行 `make test-race` 驗證全數通過（GREEN）

## 2. `Sarasa Fixed TC` 離線 `unicode-range` WOFF2 字型分片管線

- [x] 2.1 在 `frontend/scripts/prepare-fonts.mjs` 建立可重現字型切分腳本（使用 `cn-font-split` v8 將 `Sarasa Fixed TC` Regular 400 與 Bold 700 切分為 `unicode-range` WOFF2 分片與 CSS，並附 `OFL-1.1.txt` 授權檔），輸出至 `frontend/public/fonts/sarasa-fixed-tc/`，確認所有輸出檔名不以 `.` 或 `_` 開頭且不含外部 CDN 連結

## 3. 前端遷移至 `@xterm/xterm` v6 與 `go:embed` 完整性驗證

- [x] 3.1 更新 `frontend/package.json`（移除 `ghostty-web`，安裝 `@xterm/xterm` v6、`@xterm/addon-fit`、`@xterm/addon-unicode11`、`@xterm/addon-webgl`），改寫 `frontend/index.html` 與 `frontend/src/main.ts`（字型就緒等待含逾時兜底、`customGlyphs: true`、`rescaleOverlappingGlyphs: true`、`lineHeight: 1.0`、Unicode 11、`WebglAddon` 失敗自動降級 DOM、`loadingdone` 觸發 `clearTextureAtlas()`、`FitAddon` 連線初值與視窗縮放同步發送 `resize`），執行 `npm run build` 確認 TypeScript 檢查與 Vite 建置無錯誤
- [x] 3.2 更新 `frontend/embed.go` 註解並擴充 `frontend/embed_test.go` 解析內嵌 `index.html` 與字型 CSS 所參照之 JS/CSS/WOFF2 路徑，驗證全部可由 `frontend.GetFileSystem()` 成功開啟且無外部字型 CDN 相依；另以無頭 Chrome 對真實啟動的 `kittyd` 執行端對端煙霧測試，驗證載入 `/dist/`、字型就緒、WebSocket 連線、自動 `resize` 與繁體中文雙向回顯皆正常，並執行 `make test-race` 通過
- [x] 3.3 更新 `README.md` 與 `AGENTS.md`（說明預設前端為 `@xterm/xterm` v6 + 內嵌 `Sarasa Fixed TC`，並補充 `Config.CheckOrigin` 同源預設行為與自訂範例），確認文件與實作一致

## 4. 全域品質閘門與五軸審查

- [x] 4.1 依序執行 `make check`、`make coverage-check`（驗證總覆蓋率 ≥ 80%）與 `GOWORK=off make check`，確認格式、靜態檢查（0 lint issues）、競態測試與獨立建置全部通過
- [x] 4.2 針對完整 `git diff` 執行 `code-review-and-quality` 五軸審查（Correctness、Readability、Architecture、Security、Performance），解決所有 Critical / High 項目並確認符合 `web-terminal-adapter` 規格

## Workflow follow-up

- 確認所有審查與閘門通過後，執行 `openspec sync` 與 `openspec archive` 將 `upgrade-xterm-webfont-and-origin-check` 同步回 `openspec/specs/web-terminal-adapter/spec.md` 並歸檔。
- 驗證歸檔結果（`openspec validate --all --strict` 與 `openspec list --specs`）。
