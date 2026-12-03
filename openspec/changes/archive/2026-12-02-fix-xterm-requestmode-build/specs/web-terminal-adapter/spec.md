# web-terminal-adapter Spec Delta

## MODIFIED Requirements

### Requirement: 瀏覽器終端引擎與 2:1 CJK 等寬字型呈現
系統內嵌的預設瀏覽器前端 MUST 使用 `@xterm/xterm` v6（搭配 `FitAddon`、`Unicode11Addon`、`WebglAddon` 自動退回 DOM、`customGlyphs`、`rescaleOverlappingGlyphs` 與 `lineHeight: 1.0`）與內嵌嚴格 2:1 繁體中文等寬字型（`Sarasa Fixed TC` Regular 與 Bold `unicode-range` WOFF2 分片）；前端建置 MUST 明確指定 `ES2022` 目標並使用修正邏輯賦值降級缺陷之建置工具鏈，確保嚴格 ESM 執行期處理 DECRQM 模式查詢（`CSI ? Ps $ p`）時不拋 `ReferenceError` 且正常回覆 DECRPM，不凍結寫入佇列；啟動時 MUST 等待字型就緒、於分片載入時更新圖集，並於連線就緒及尺寸變更時送出 JSON `resize`。

#### Scenario: 字型就緒後初始化終端並維持 2:1 等寬對齊
- **WHEN** 瀏覽器開啟 `/dist/` 載入預設終端頁面
- **THEN** 前端等待 `Sarasa Fixed TC` 字型就緒後才開啟終端、套用 Unicode 11 寬度與 `customGlyphs` 框線繪製，且後續按需載入的字型分片觸發 `clearTextureAtlas()` 重繪

#### Scenario: 連線開啟與視窗縮放自動同步終端尺寸
- **WHEN** WebSocket 連線開啟或瀏覽器視窗尺寸改變
- **THEN** 前端透過 `FitAddon` 重新計算行列數並經由 Text 訊息送出 `{"type":"resize","rows":<rows>,"cols":<cols>}` 通知後端

#### Scenario: WebGL 不可用時自動降級至 DOM 渲染
- **WHEN** 用戶端瀏覽器環境不支援 WebGL2 或 WebGL context 遺失
- **THEN** 前端自動退回 `@xterm/xterm` 預設 DOM 渲染器，終端串流、中文輸入與縮放功能維持正常運作

#### Scenario: 處理 DECRQM 模式查詢不拋例外並正常回覆 DECRPM
- **WHEN** 後端於 WebSocket 建立後立即送出 DECRQM 私人模式查詢（例如 `ESC[?2026$p`、`ESC[?2027$p`）及後續終端畫面資料
- **THEN** 瀏覽器嚴格 ESM 環境下 `InputHandler.requestMode` 不拋出 `ReferenceError` 或任何未捕獲例外，終端透過 WebSocket 回覆對應 DECRPM（`ESC[?2026;<n>$y`、`ESC[?2027;<n>$y`），且 `WriteBuffer` 持續正常解析並渲染後續畫面資料

#### Scenario: 內嵌前端建置產物不含未宣告變數降級缺陷
- **WHEN** 系統驗證內嵌於 `go:embed` 之預編譯 JavaScript bundle
- **THEN** bundle 內的 `requestMode` 方法存在且不含 esbuild 降級邏輯賦值遺失宣告之缺陷模式（`void 0||(<id>={})`）
