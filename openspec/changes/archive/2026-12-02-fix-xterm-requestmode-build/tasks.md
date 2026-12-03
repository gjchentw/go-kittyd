# Tasks

## 1. Go 內嵌資產迴歸防護（TDD RED）

- [x] 1.1 先於 `frontend/embed_test.go` 新增測試驗證內嵌 `.js` bundle 必須包含 `requestMode(` 且全檔與 `requestMode` 方法體不得出現 esbuild 邏輯賦值降級遺失宣告模式（`void 0||(<id>={})`），執行 `go test ./frontend` 確認針對現有 `v0.2.0` 產物精準失敗（RED）

## 2. 升級 Vite 7／esbuild >= 0.28.2 並設定 ES2022 建置目標（TDD GREEN）

- [x] 2.1 更新 `frontend/package.json` 將 `vite` 升級至 `^7.3.8` 並執行 `npm install` 更新 `frontend/package-lock.json`，驗證鎖檔與 `node_modules/esbuild/package.json` 版本皆 `>= 0.28.2`
- [x] 2.2 於 `frontend/vite.config.js` 設定 `build.target: 'es2022'` 並執行 `npm run build` 重新產出 `frontend/dist/`（確認 `dist/fonts/` 字型分片保留完整），隨後執行 `make test-race` 驗證全套 Go 測試含新增 `embed_test.go` 防呆檢查全數通過（GREEN）

## 3. 真實瀏覽器 DECRQM 執行期驗證

- [x] 3.1 新增可重複執行之瀏覽器冒煙驗證腳本（`frontend/scripts/verify-decrqm.mjs` 或等價測試工具），啟動內嵌新版 `dist/` 的測試 `kittyd` 伺服器並以 Headless Chrome / Playwright 連線，送出 `ESC[?2026$p`、`ESC[?2027$p` 與後續文字輸出，驗證 Console 零 `ReferenceError` / `pageerror`、後端收到合法 DECRPM 回覆（`ESC[?2026;<n>$y` 與 `ESC[?2027;<n>$y`）且後續終端輸出正常顯示

## 4. 品質門檻與五軸審查

- [x] 4.1 執行完整驗證（`openspec validate fix-xterm-requestmode-build --strict`、`make check`、`make coverage-check`、`GOWORK=off make check`、`GOWORK=off make coverage-check`）並針對完整 `git diff` 完成五軸程式碼審查（Correctness / Readability / Architecture / Security / Performance），確認零阻塞問題

## Workflow follow-up

- 待審閱確認後，於 `go-kittyd` 同步規格、歸檔變更、commit 並釋出 `v0.2.1` tag。
- 隨後於 `go-qkmj` 升級 `github.com/gjchentw/go-kittyd` 至 `v0.2.1`（不提交任何 `replace`），驗證 `make check`、`GOWORK=off make check`，並以瀏覽器開啟 `https://localhost:8443` 確認登入畫面正常呈現且 Console 無 `ReferenceError`。
