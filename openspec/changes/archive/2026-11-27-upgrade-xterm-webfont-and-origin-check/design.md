# Design

## Context

請見 [proposal.md](./proposal.md) 了解背景動機與變更範圍，並見 [specs/web-terminal-adapter/spec.md](./specs/web-terminal-adapter/spec.md) 了解具體行為規範。

目前 `go-kittyd` 相關檔案現況如下：
- `pkg/kittyd/server.go`：套件層級變數 `var upgrader = websocket.Upgrader{CheckOrigin: func(_ *http.Request) bool { return true }}` 寫死放行所有來源，且 `Config` 尚未提供 `CheckOrigin` 欄位。
- `frontend/`：以 Vite 5 + TypeScript 5 建置至 `frontend/dist/`，目前相依 `ghostty-web@^0.4.0`；`frontend/src/main.ts` 僅有試探性的 `ResizeObserver` 與未完成的 resize 註解，缺少實際 `FitAddon`、WebGL 渲染與離線等寬 CJK 字型設定。
- `frontend/embed.go`：使用 `//go:embed dist/*` 搭配 `fs.Sub(distFS, "dist")` 提供 `http.FileSystem`，可自動遞迴內嵌 `dist/assets/*` 與 `dist/fonts/*`（不含點或底線開頭之檔案）。

## Goals / Non-Goals

**Goals:**
- 將預設內嵌前端平滑切換為 `@xterm/xterm` v6（`FitAddon` + `Unicode11Addon` + `WebglAddon` 自動退回 DOM），確保 Unicode 框線零縫隙、繁體中文 IME 與 2:1 等寬字型對齊在跨瀏覽器環境穩定運作。
- 以可重現的建置腳本將 `Sarasa Fixed TC`（OFL-1.1，Regular 400 + Bold 700）預切為 `unicode-range` WOFF2 分片並隨 `frontend/dist/` 內嵌，讓下游 Go 消費端零 Node.js、零外部 CDN、首屏僅載入必要分片（~200–400 KB）。
- 於 Go 後端以最小且零編譯破壞的方式新增 `Config.CheckOrigin`，並將未設定時的預設行為強化為同源防護（防止跨站 WebSocket 劫持 CSWSH）。
- 維持既有 WebSocket 協定（Binary I/O + Text JSON `resize`）、`ginmill` 整合與全部 Go 測試品質閘門（`make check`、`make coverage-check` ≥ 80%、`GOWORK=off make check`）。

**Non-Goals:**
- 不變更 WebSocket 傳輸協定或新增後端控制訊息型別（僅沿用既有 `{"type":"resize","rows":N,"cols":M}`）。
- 不新增自訂前端主題設定 UI 或字型切換面板（下游若有客製前端需求，仍透過 `Config.Dist` 注入）。
- 不將 `Sarasa Fixed TC` 原始大型 `.ttf` 檔（~28 MB）提交進 Git 版本庫；僅提交字型切分腳本、OFL-1.1 授權檔與預切完成的 `frontend/dist/`（WOFF2 分片與建置產物）。

## Decisions

### 1. 前端引擎選用 `@xterm/xterm` v6（取代 `ghostty-web@0.4.0`）
- **決策**：移除 `ghostty-web`，改採 `@xterm/xterm@6`、`@xterm/addon-fit`、`@xterm/addon-unicode11`、`@xterm/addon-webgl`。初始化配置包含 `fontFamily: "'Sarasa Fixed TC', monospace"`、`lineHeight: 1.0`、`customGlyphs: true`、`rescaleOverlappingGlyphs: true` 與 `unicode.activeVersion = '11'`。
- **理由**：
  - `coder/ghostty-web` 最後正式版停留在 `v0.4.0`（2025-12），仍存在框線縫隙（`#126`）、cell 寬度浮點偏移（`#207`）、CJK IME（`#97`/`#119`）與 WASM 記憶體問題（`#141`/`#210`）。
  - `@xterm/xterm` v6 為 VS Code 同源維護的業界標準，經真實 Chrome WebGL 實測確認在 80×24 Charm v2 繁體中文畫面下框線無縫且字跡銳利。
  - `WebglAddon` 掛載時包覆 `try/catch` 並註冊 `onContextLoss` 退回 DOM renderer，確保無 WebGL 環境（例如無頭測試、舊裝置、受限瀏覽器）仍能正常運作。
- **替代方案**：
  - 升級 `ghostty-web` 至 `next` 分支 → 上游未釋出穩定版且 CJK IME / 框線問題未解。
  - 改用 `wiedymi/restty` → 單人維護且為 `v0.3.0`，且直接載入完整 TTF 至記憶體，無法享受 CSS `unicode-range` 按需分片。

### 2. 內嵌 WebFont 選用 `Sarasa Fixed TC`（Regular + Bold）搭配 `cn-font-split` `unicode-range` 分片
- **決策**：
  - 選用 `Sarasa Fixed TC`（OFL-1.1，`Fixed` 變體無程式連字、破折號半形、嚴格 1:2 半全形比例、台灣繁體標準字形）的 Regular（400）與 Bold（700）兩個字重。
  - 在 `frontend/scripts/prepare-fonts.mjs` 提供可重現的字型準備腳本，使用 `cn-font-split` v8 將 `SarasaFixedTC-Regular.ttf` 與 `SarasaFixedTC-Bold.ttf` 切分為 `unicode-range` WOFF2 分片與 CSS 檔，直接輸出至 `frontend/dist/fonts/sarasa-fixed-tc/{regular,bold}/`（連同 `OFL-1.1.txt` 授權檔），並於 `frontend/vite.config.js` 保留 `dist/fonts/` 與僅清理 `dist/assets/`，避免版本庫中重複存放兩份字型資產，最後由 `frontend/embed.go` 的 `//go:embed dist/*` 自動內嵌。
  - 切分檔案命名確保**不以 `.` 或 `_` 開頭**，避免被 Go `//go:embed dist/*` 預設規則略過。
  - `frontend/src/main.ts` 啟動時先呼叫 `Promise.allSettled([document.fonts.load('400 16px "Sarasa Fixed TC"'), document.fonts.load('700 16px "Sarasa Fixed TC"')])` 與 `document.fonts.ready`（輔以逾時保護，避免異常網路永遠阻塞），就緒後再呼叫 `term.open()` 與 `fitAddon.fit()`；並註冊 `document.fonts.addEventListener('loadingdone', ...)`，當新出現的中文分片下載完成時呼叫 `term.clearTextureAtlas()` 重繪 WebGL 字元圖集。
- **理由**：
  - 實測比較三顆字型後：`Cubic 11` 拉丁 `'W'` 過寬導致 `xterm.js` cell 寬度拉爆（18px）；`Fusion Pixel 12px Monospaced` 雖單檔 938 KB 但無原生 Bold，偽粗體在高密度牌河會微微沾黏；`Sarasa Fixed TC`（Regular + Bold）是清晰度與對齊度唯一零妥協的解。
  - `unicode-range` 分片讓瀏覽器首屏只下載實際顯示字元所需的少數分片（約 200–400 KB），兼顧離線自託管與首屏速度。
- **替代方案**：
  - 僅內嵌 Regular 單字重 → 體積可減半（~5–6 MB），但 ANSI Bold（`\x1b[1m`）會觸發瀏覽器偽粗體略微模糊；考量伺服器 Go binary 增加約 10–12 MB 仍在合理範圍且畫面質感差異明顯，採 Regular + Bold 雙字重（同時保留下游透過 `Config.Dist` 替換輕量前端的彈性）。

### 3. `FitAddon` 與視窗尺寸同步防抖
- **決策**：在 `ResizeObserver` 與 `window.resize` 事件中使用 `requestAnimationFrame`（或輕量防抖）呼叫 `fitAddon.fit()`，並監聽 `term.onResize(({ rows, cols }) => sendResize(rows, cols))`；同時在 `socket.onopen` 時立即 `fitAddon.fit()` 並主動送出一次初始 `resize` 訊息，避免連線初期後端尚未取得瀏覽器實際行列數。
- **理由**：確保不論 `socket.onopen` 與初次 `fit()` 的先後順序如何，後端都能收到準確的初始終端尺寸，並避免拖曳視窗時對後端產生過量 `resize` 訊息風暴。

### 4. `Config.CheckOrigin` 與預設同源檢查實作
- **決策**：
  - 在 `Config` 新增 `CheckOrigin func(r *http.Request) bool`。
  - 移除套件層級允許所有來源的 `var upgrader`，改於 `HandleWebsocket` 內透過輕量 `websocket.Upgrader{CheckOrigin: cfg.CheckOrigin}` 建立升級器（`websocket.Upgrader` 是純值 struct，零額外分配成本，且避免跨實例共用可變狀態）。
  - 當 `cfg.CheckOrigin == nil` 時，直接依賴 `gorilla/websocket` 內建的 `checkSameOrigin` 行為：無 `Origin` 標頭時放行；有 `Origin` 標頭時解析 URL 並以大小寫不敏感比對 `Origin.Host == r.Host`，不符時 `Upgrade` 自動回應 HTTP `403 Forbidden` 並回傳錯誤（不進入 `SessionFactory`）。
- **理由**：重用 `gorilla/websocket` 經長期安全審查的同源比對實作，不重複造輪子、不引入全域狀態，並完全符合 `AGENTS.md` 安全基線。
- **替代方案**：維持 `CheckOrigin == nil` 時放行所有來源 → 違反 `AGENTS.md` 安全基線（禁止生產預設 allow-all），且會使所有未額外設定的部署暴露於 CSWSH 風險。

## Risks / Trade-offs

- **[Risk] `frontend/dist/fonts/` 內嵌雙字重 WOFF2 分片使 Go 執行檔體積增加約 10–12 MB，且 Git 倉庫增加預編譯資產檔案** → **Mitigation**: 僅打包 Regular + Bold（不含 Italic/Light/SemiBold），不提交未壓縮的 `.ttf` 原始檔；因採 `unicode-range` 分片，瀏覽器端首屏傳輸仍僅 ~200–400 KB；若特定下游在意執行檔體積，可透過 `Config.Dist` 注入自訂輕量資產。
- **[Risk] `go:embed dist/*` 預設會忽略底線（`_`）或點（`.`）開頭的檔名，若 `cn-font-split` 或 Vite 產出這類檔名將導致 404** → **Mitigation**: 確認 Vite 與 `cn-font-split` 輸出檔名規範（或於 `frontend/embed_test.go` 撰寫自動化測試，讀取 `index.html` 與字型 CSS 中參照的資產並驗證皆可透過 `frontend.GetFileSystem()` 成功開啟）。
- **[Risk] 預設 `CheckOrigin` 從 allow-all 改為同源檢查，若既有外部部署採前後端跨網域掛載可能被 `403` 拒絕** → **Mitigation**: 於 `proposal.md` 與 `README.md` 明確說明同源預設策略與 `Config.CheckOrigin` 自訂範例，並在 `pkg/kittyd/websocket_test.go` 完整測試同源、無 Origin、跨來源拒絕與自訂白名單四種情境。
- **[Risk] 舊瀏覽器或受限環境無 WebGL2 支援，或分片字型載入慢導致啟動卡住** → **Mitigation**: `WebglAddon` 失敗自動降級 DOM；`document.fonts.load` 加入短逾時（例如 1500ms）兜底，確保終端必然啟動且後續 `loadingdone` 會自動補刷字元圖集。
