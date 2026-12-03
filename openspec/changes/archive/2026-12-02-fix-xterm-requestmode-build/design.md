# Design

## Context

`go-kittyd` 透過 `frontend/embed.go` 以 `//go:embed all:dist` 內嵌預編譯瀏覽器終端產物，使下游 Go 消費端（如 `go-qkmj`）零 Node.js 相依即可直接提供網頁終端。動機與事故根因見 `proposal.md`；經實查確認：
- Vite 6.4.6 預設 `build.target` 為 `ESBUILD_MODULES_TARGET = ["es2020", "edge88", "firefox78", "chrome87", "safari14"]`（不支援 ES2021 `||=`）。
- 上游已確認此缺陷為 `xtermjs/xterm.js#5800` 與 `evanw/esbuild#4508`，並已於 `esbuild 0.28.2` 修正。
- `vite@7.3.8` 原生宣告 `"esbuild": "^0.27.0 || ^0.28.0"`，可直接解析安裝 `esbuild@0.28.2` 且維持 Rollup + esbuild 架構，不涉及 Vite 8 Rolldown 跨代遷移。
- Bubble Tea v2 底層的 `github.com/charmbracelet/ultraviolet` 於連線啟動時必定送出 `ESC[?2026$p` 與 `ESC[?2027$p`（DECRQM），因此任何 Bubble Tea v2 應用都會立即命中 `InputHandler.requestMode`。

## Goals / Non-Goals

**Goals:**
- 雙重根治缺陷：升級至 `vite ^7.3.8`（連帶鎖定 `esbuild >= 0.28.2`）**且**在 `frontend/vite.config.js` 明定 `build.target: 'es2022'`（與 `tsconfig.json` 一致），確保 `||=` 不被降級且即使未來有其他語法降級也不再受 `evanw/esbuild#4508` 影響。
- 以 TDD 建立雙層迴歸防護：
  1. Go 單元測試層（`frontend/embed_test.go`）：純 Go 零外部工具相依，每次 `go test ./...` 與 CI 皆自動檢查內嵌 JS bundle 不含未宣告賦值缺陷模式。
  2. 瀏覽器執行期層（`frontend/scripts/verify-decrqm.mjs` 或等價測試）：以真實瀏覽器載入內嵌 `/dist/` 連線測試後端，驗證 `ESC[?2026$p` / `ESC[?2027$p` 零 `ReferenceError`、回覆 DECRPM 且後續畫面正常渲染。
- 完整保留既有離線 `Sarasa Fixed TC` WOFF2 字型分片、`kittydFontsPlugin` 與所有 Go 公開契約。

**Non-Goals:**
- 不升級至 Vite 8（Rolldown），避免引入不必要的 bundler 跨代變更風險。
- 不變更 `@xterm/xterm` 6.0.0 原始碼或改採 `terser` 壓縮器。
- 不修改 `go-kittyd` 的 Go 公開 API、WebSocket 協定或 `CheckOrigin` 邏輯。

## Decisions

### Decision 1：升級至 `vite ^7.3.8`（原生引入 `esbuild 0.28.2`）並明定 `build.target: 'es2022'`
- **做法**：
  - 於 `frontend/package.json` 將 `vite` 升級至 `^7.3.8` 並重新產生 `frontend/package-lock.json`，確認鎖檔中 `esbuild` 版本 `>= 0.28.2`（目前最新版為 `0.28.2`）。
  - 於 `frontend/vite.config.js` 的 `build` 區塊新增 `target: 'es2022'`，與 `frontend/tsconfig.json` 的 `"target": "ES2022"` 保持單一真相來源。
  - 執行 `npm run build` 重新產出 `frontend/dist/index.html` 與 `frontend/dist/assets/*`（`emptyOutDir: false` 與 `kittydFontsPlugin` 僅更新 `dist/assets/`，不覆蓋 `dist/fonts/`）。
- **原因**：
  - `vite@7.3.8` 原生支援 `esbuild ^0.28.0`，比在 Vite 6 使用 npm `overrides` 覆寫 semver 範圍乾淨可靠；
  - 搭配 `build.target: 'es2022'`，即使 esbuild 未來變動也不會降級 `||=`，同時保留 esbuild minify 的體積與速度優勢；
  - `ES2022` 瀏覽器支援基線（Chrome 94+ / Edge 94+ / Firefox 93+ / Safari 15.4+）與 `@xterm/xterm` v6 及 WebGL2 的現代瀏覽器前提完全吻合。
- **備案考量**：
  - 僅設 `build.target: 'es2022'` 不升 esbuild → 仍留有 `esbuild 0.25.12` 已知缺陷；
  - 改用 `build.minify: 'terser'` → 需新增依賴且建置變慢，沒有必要；
  - 直升 Vite 8 → 切換至 Rolldown 屬於大版本架構變更，超出本次最小精準修復範圍。

### Decision 2：Go 靜態防呆測試（`frontend/embed_test.go`）設計
- **做法**：
  - 遵循 `golang-design-patterns` 與 `use-modern-go`：於套件層級預先編譯正則表達式（`regexp.MustCompile`），不引入任何外部依賴或執行期命令。
  - 在 `frontend/embed_test.go` 針對 `index.html` 所參照之內嵌 `.js` bundle 驗證：
    1. 必含 `requestMode(` 方法定義（確保檢查目標實際存在，不因找不到而假性通過）；
    2. 全檔及 `requestMode` 方法定義開頭段落絕不匹配 `void 0\|\|\([A-Za-z_$][\w$]*=\{\}\)`（精準命中 `evanw/esbuild#4508` 降級後遺失宣告之特徵）。
  - 實作順序嚴格遵循 TDD：先在 `frontend/embed_test.go` 加入此測試並執行 `go test ./frontend` 觀察針對現有 `v0.2.0` bundle 確切 RED 失敗，再升級建置並重產 `dist/` 轉 GREEN。

### Decision 3：真實瀏覽器 DECRQM 執行期驗證（`go-kittyd` 與 `go-qkmj` 雙階段）
- **做法**：
  - 在 `go-kittyd/frontend/scripts/verify-decrqm.mjs`（或搭配本機 `go run` 臨時測試後端＋Playwright/Chrome）實作可重複執行的瀏覽器冒煙驗證流程：
    1. 啟動提供內嵌 `frontend.GetFileSystem()` 與自訂 `Terminal` 的測試 `kittyd` 伺服器；
    2. WebSocket 連線後，後端立即寫入 `"\x1b[?2026$p\x1b[?2027$p"` 及後續驗證字串（例如 `"DECRQM_OK\r\n"`）；
    3. 瀏覽器端監聽 `pageerror` 與 `console.error`，確認零 `ReferenceError` 且終端畫面實際渲染出 `"DECRQM_OK"`；
    4. 後端讀取客戶端回傳位元組流，驗證收到符合格式的 DECRPM 回覆（`\x1b[?2026;[0-4]\$y` 與 `\x1b[?2027;[0-4]\$y`）。
  - 完成 `go-kittyd` 發版 `v0.2.1` 後，於 `go-qkmj` 升級 `go.mod` 相依至 `v0.2.1`，執行 `make check`、`GOWORK=off make check`，並以真實 TLS `go-qkmj` + Headless Chrome 開啟 `https://localhost:8443` 驗證登入畫面完整呈現且 Console 零錯誤。

## Risks / Trade-offs

- **[Risk] Vite 7 對 `kittydFontsPlugin` 或 `vite.config.js` 的行為細微差異可能影響 `dist/fonts/` 或 `index.html` 注入**
  → **Mitigation**：既有 `frontend/embed_test.go` 會完整驗證 `index.html` 參照的所有 JS/CSS/WOFF2 分片、零外部 CDN 與 OFL 授權檔；升級建置後立即以 `go test -race ./...` 與真實瀏覽器確認字型與資產完整無缺。
- **[Risk] 跨 Repo 發版順序若未先將 `go-kittyd` `v0.2.1` 推送至遠端，下游 `go-qkmj` 的 `GOWORK=off make check` 無法解析新版本**
  → **Mitigation**：嚴守 bottom-up 發版紀律（先在 `go-kittyd` 完成 `make check` + `GOWORK=off make check` + 歸檔 + commit + tag `v0.2.1` + push；再於 `go-qkmj` 執行 `go get github.com/gjchentw/go-kittyd@v0.2.1 && go mod tidy` 並驗證 `GOWORK=off make check`）。

## Migration Plan

1. **上游修復（`go-kittyd`）**：依 `tasks.md` 完成 TDD 紅燈測試、升級 `vite@^7.3.8` + `esbuild >= 0.28.2`、設定 `build.target: 'es2022'`、重建 `frontend/dist/`、通過雙模式 `make check` 與真實瀏覽器 DECRQM 驗證。
2. **上游歸檔與釋出**：同步 `web-terminal-adapter` 主規格、歸檔變更、commit 並打上 `v0.2.1` tag 推送至 GitHub。
3. **下游升級（`go-qkmj`）**：升級 `go.mod` / `go.sum` 至 `github.com/gjchentw/go-kittyd v0.2.1`（絕不加入 `replace`），通過 `make check`、`GOWORK=off make check` 及實機瀏覽器開啟 `https://localhost:8443` 驗證。
4. **回滾策略**：若升級後發現非預期瀏覽器相容問題，可立即於 `go-qkmj` 回退 `go-kittyd` 版本並保留 `build.target: 'es2021'` 備案。
