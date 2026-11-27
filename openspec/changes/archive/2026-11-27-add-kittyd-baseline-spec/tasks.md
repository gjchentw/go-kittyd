# Tasks

## 1. 內嵌前端與參考終端實作（TDD + 安全邊界修補）

- [x] 1.1 新增 `frontend/embed_test.go` 驗證 `frontend.GetFileSystem()` 可開啟並讀取 `index.html`，執行 `make test-race` 確認 `frontend` 套件測試通過
- [x] 1.2 整理 `pkg/kittyd/echo.go`（消除未使用參數 lint 警告）與 `pkg/kittyd/echo_test.go`（改用 `require` 斷言），執行 `make test-race` 確認 `EchoTerminal` 測試通過
- [x] 1.3 以 TDD 重構 `OSCommandTerminal`：先補齊 `Resize` 非法／溢位邊界值（`<=0`、`>65535`）與 PTY `Write`/`Read`/`Resize`/`TERM=xterm-kitty`/`Close` 測試，再將 `Resize` 改為範圍驗證搭配 `pty.Setsize`（移除 `unsafe` 匯入）並妥善處理 `Close` 錯誤，執行 `make test-race` 驗證全數通過

## 2. WebSocket 雙向串流、控制協定與協同關閉（TDD）

- [x] 2.1 以 TDD 在 `pkg/kittyd` 撰寫真實端對端 WebSocket 測試（透過 `httptest.NewServer`、`ginmill.Server` 與 `gorilla/websocket.DefaultDialer`），涵蓋雙向 Binary 透傳、多後端實作替換（`EchoTerminal` 與自訂轉換 `Terminal`）、獨立工作階段隔離、JSON `resize` 轉發、無效或未知 Text 訊息忽略、`SessionFactory` 失敗回傳 Text 錯誤、`SessionFactory == nil` 安全中止，以及客戶端先關閉／終端先 EOF／終端 `Write` 失敗三種情境下的協同關閉與零阻塞返回
- [x] 2.2 重構 `pkg/kittyd/server.go` 的 `HandleWebsocket`：拆分為專責 pump 輔助函式以降低圈複雜度（≤ 15）、導入 `sync.Once` 協同關閉 `conn` 與 `term`、統一使用注入或預設的 `Logger`、以 `errors.Is(err, io.EOF)` 判斷結束並妥善處理 `WriteMessage`/`Resize` 錯誤，執行 `make test-race` 驗證所有 WebSocket 測試無競態且無阻塞地通過

## 3. 雙模式掛載、獨立伺服器生命週期與 Lint 清零

- [x] 3.1 修正 `pkg/kittyd/server.go` 的 `Logger.Printf`（`interface{}` → `any`）、`upgrader.CheckOrigin` 未使用參數、`Start` 的 `http.Server.ReadHeaderTimeout`、移除訊號迴圈中的 `defer cancel()` 並補上 `defer signal.Stop(quit)`，整理匯入分組
- [x] 3.2 補齊 `ginmill` 共存掛載測試（驗證 `GET /ws`、`GET /dist/*filepath`、自訂 `Config.Dist` 與應用既有路由共存）、零值 `Config{}` 預設組態測試與獨立模式測試，同時清理 `pkg/kittyd/kittyd_test.go` 與 `pkg/kittyd/server_test.go` 的既有 lint 問題（`http.NoBody`、`exec.CommandContext`、`testifylint`、`nilnil`、`revive`、`errcheck`），執行 `make test-race` 確認全數通過

## 4. 全域品質閘門與審查驗證

- [x] 4.1 依序執行 `make check`、`make coverage-check`（驗證總覆蓋率 ≥ 80%）與 `GOWORK=off make check`，確認格式、靜態檢查（0 lint issues）、競態測試與獨立建置皆全部通過
- [x] 4.2 針對完整 `git diff` 執行 `code-review-and-quality` 五軸審查（Correctness、Readability、Architecture、Security、Performance），解決所有 Critical / High 項目並確認公開 API 與 `web-terminal-adapter` 規格完全一致

## Workflow follow-up

- 確認所有審查與閘門通過後，執行 `openspec archive` 將 `add-kittyd-baseline-spec` 歸檔至 `openspec/specs/web-terminal-adapter/spec.md`。
- 驗證歸檔結果（`openspec validate --all --strict` 與 `openspec list --specs`）。
