# Spec Delta

## MODIFIED Requirements

### Requirement: 內嵌前端靜態資產供應與零建置門檻
系統 MUST 預設透過 `go:embed` 內嵌預編譯瀏覽器終端資產（包含終端執行腳本、樣式與離線等寬 CJK WebFont `unicode-range` WOFF2 分片）並於 `GET /dist/*filepath` 提供服務，使下游 Go 消費端無需安裝 Node.js 亦無需依賴外部 CDN 即可建置執行；同時 MUST 允許透過 `Config.Dist` 注入自訂 `http.FileSystem` 取代內嵌資產。

#### Scenario: 預設設定直接供應內嵌前端資產
- **WHEN** 使用預設組態啟動並向 `GET /dist/` 或 `GET /dist/index.html` 發送請求
- **THEN** 系統以 HTTP `200 OK` 回傳內嵌的前端入口 HTML 內容

#### Scenario: 預設設定離線供應內嵌字型分片且零外部 CDN 相依
- **WHEN** 使用預設組態啟動並請求內嵌入口頁所參照之腳本、樣式與字型分片資源
- **THEN** 所有資產皆可由 `GET /dist/*filepath` 以 HTTP `200 OK` 回傳，且無任何對外部字型 CDN 的參照

#### Scenario: 透過自訂檔案系統覆寫前端靜態資產
- **WHEN** 呼叫端於 `Config.Dist` 提供自訂 `http.FileSystem` 並向 `GET /dist/<custom-file>` 發送請求
- **THEN** 系統剝除 `/dist` 前綴並供應自訂檔案系統中的對應檔案內容

## ADDED Requirements

### Requirement: 瀏覽器終端引擎與 2:1 CJK 等寬字型呈現
系統內嵌的預設瀏覽器前端 MUST 使用 `@xterm/xterm` v6（搭配 `FitAddon`、`Unicode11Addon`、`WebglAddon` 自動退回 DOM、`customGlyphs`、`rescaleOverlappingGlyphs` 與 `lineHeight: 1.0`）與內嵌嚴格 2:1 繁體中文等寬字型（`Sarasa Fixed TC` Regular 與 Bold `unicode-range` WOFF2 分片）；啟動時 MUST 等待字型就緒後再初始化終端量測格寬，於後續字型分片載入完成時更新字元圖集，並於連線就緒及容器尺寸變更時自動發送 JSON `resize` 控制訊息。

#### Scenario: 字型就緒後初始化終端並維持 2:1 等寬對齊
- **WHEN** 瀏覽器開啟 `/dist/` 載入預設終端頁面
- **THEN** 前端等待 `Sarasa Fixed TC` 字型就緒後才開啟終端、套用 Unicode 11 寬度與 `customGlyphs` 框線繪製，且後續按需載入的字型分片觸發 `clearTextureAtlas()` 重繪

#### Scenario: 連線開啟與視窗縮放自動同步終端尺寸
- **WHEN** WebSocket 連線開啟或瀏覽器視窗尺寸改變
- **THEN** 前端透過 `FitAddon` 重新計算行列數並經由 Text 訊息送出 `{"type":"resize","rows":<rows>,"cols":<cols>}` 通知後端

#### Scenario: WebGL 不可用時自動降級至 DOM 渲染
- **WHEN** 用戶端瀏覽器環境不支援 WebGL2 或 WebGL context 遺失
- **THEN** 前端自動退回 `@xterm/xterm` 預設 DOM 渲染器，終端串流、中文輸入與縮放功能維持正常運作

### Requirement: WebSocket 來源（Origin）可組態驗證與預設同源防護
系統 MUST 於 `Config` 提供可選的 `CheckOrigin func(r *http.Request) bool` 欄位以控制 `GET /ws` 的來源檢查；當 `Config.CheckOrigin` 為 `nil` 時，系統 MUST 預設執行同源檢查（允許缺少 `Origin` 標頭的非瀏覽器請求，或 `Origin` 主機與請求 `Host` 相符的同源請求，拒絕跨來源請求並回應 HTTP `403 Forbidden`）；當設定自訂 `Config.CheckOrigin` 時，系統 MUST 依該函式回傳值決定是否允許升級。

#### Scenario: 預設同源檢查放行同源瀏覽器與無 Origin 非瀏覽器請求
- **WHEN** `Config.CheckOrigin` 為 `nil`，用戶端分別以無 `Origin` 標頭或 `Origin` 主機與請求 `Host` 相符的標頭請求升級 `GET /ws`
- **THEN** 系統允許 WebSocket 升級並建立終端工作階段

#### Scenario: 預設同源檢查拒絕跨來源 WebSocket 升級請求
- **WHEN** `Config.CheckOrigin` 為 `nil`，用戶端攜帶與請求 `Host` 不同的 `Origin` 標頭（例如 `https://evil.example`）請求升級 `GET /ws`
- **THEN** 系統拒絕升級、回應 HTTP `403 Forbidden`，且不呼叫 `SessionFactory`

#### Scenario: 自訂 CheckOrigin 覆寫預設來源檢查策略
- **WHEN** 呼叫端設定 `Config.CheckOrigin` 僅放行特定白名單來源（例如 `https://app.example`）
- **THEN** 來自 `https://app.example` 的升級請求成功建立連線，而其他來源請求被拒絕並回應 HTTP `403 Forbidden`
