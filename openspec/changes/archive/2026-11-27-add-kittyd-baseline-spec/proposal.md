# Proposal

## Why

`go-kittyd` 已有可運作的網頁終端轉接實作與內嵌前端資產，但目前尚未建立任何 OpenSpec 基準規格（baseline spec），導致核心設計精神、WebSocket 雙向串流與控制協定、內嵌資產供應契約與生命週期保證皆缺乏正式規範；同時現有實作存在連線關閉時雙向 pump goroutine 可能永久阻塞、`OSCommandTerminal.Resize` 使用 `unsafe.Pointer` 且缺少邊界檢查、`Start` 伺服器未設定 `ReadHeaderTimeout` 與迴圈內 `defer cancel()`、34 項 lint 問題，以及缺少真實端對端 WebSocket 測試（目前總覆蓋率僅 52.9%）。在下游專案（如 `go-qkmj`）依賴並進一步擴充之前，必須先依據現況鎖定 `go-kittyd` 作為單一能力套件的基準規格與品質底線，確保未來持續演進不會偏離其後端無關、可插拔的本質。

## What Changes

- 為 `go-kittyd` 建立單一核心能力 `web-terminal-adapter` 的基準規格，明文化其「後端無關的 Web／WebSocket 終端橋接器」精神：將瀏覽器終端呈現與 WebSocket 傳輸／控制協定從具體終端後端徹底解耦，不混入任何下游業務邏輯。
- 明文化既有雙模式掛載契約：既可透過 `ginmill`（`IKittyd` + `Features`）以可插拔模組方式掛載至任意 Gin 應用，也可透過 `Start` 獨立啟動（支援預設位址、根路徑導向、POSIX `SIGHUP` 重載與 `SIGINT`/`SIGTERM` 優雅關閉）。
- 明文化既有內嵌前端資產供應契約（透過 `go:embed` 內嵌預編譯資產，使下游 Go 消費端零 Node.js 建置門檻，並允許以 `Config.Dist` 抽換自訂資產）。
- 在完全維持既有公開 API（`Terminal`、`SessionFactory`、`Logger`、`Config`、`IKittyd`、`New`、`Features`、`Start`、`EchoTerminal`、`OSCommandTerminal`、`frontend.GetFileSystem`）向後相容的前提下，修補基準品質與生命週期缺口：
  - 修正 `HandleWebsocket` 雙向讀寫 pump 的協同關閉機制，避免任一端斷線時另一端 goroutine 洩漏，並降低函式圈複雜度與補齊錯誤處理。
  - 將 `OSCommandTerminal.Resize` 改以 `creack/pty` 的 `pty.Setsize` 並加入行列數範圍驗證，移除 `unsafe.Pointer` 系統呼叫與整數溢位風險。
  - 為 `Start` 建立的 `http.Server` 補上 `ReadHeaderTimeout`，修正訊號迴圈中的 `defer cancel()` 與 `signal.Stop` 資源回收。
  - 清理既有 34 項 `golangci-lint` 問題，並補齊真實端對端 WebSocket（含雙向二進位串流、`resize` 控制訊息、錯誤回報、雙向斷線回收與多後端替換）與內嵌靜態資產測試，使測試覆蓋率達 80% 以上並通過 `-race`。

## Capabilities

### New Capabilities

- `web-terminal-adapter`: 後端無關的 Web／WebSocket 終端轉接能力，涵蓋最小終端與工作階段工廠抽象、WebSocket 雙向二進位與視窗尺寸控制協定、內嵌靜態前端資產供應、`ginmill` 可插拔掛載與獨立伺服器生命週期管理，以及內建參考終端實作（`EchoTerminal`、`OSCommandTerminal`）。

### Modified Capabilities

<!-- 目前尚無既有規格，無需列出修改能力。 -->

## Impact

- 規格文件：新增 `openspec/changes/add-kittyd-baseline-spec/specs/web-terminal-adapter/spec.md`，歸檔後將成為 `openspec/specs/web-terminal-adapter/spec.md`。
- 受影響程式碼：`pkg/kittyd/server.go`、`pkg/kittyd/echo.go`、`pkg/kittyd/kittyd.go`、`pkg/kittyd/*_test.go`、`frontend/embed_test.go`（新增測試）。
- 公開 API 相容性：**無破壞性變更（Zero Breaking Changes）**；`Logger.Printf` 參數型別 `interface{}` 調整為 Go 內建別名 `any` 與原本 100% 型別等價。
- 依賴與下游影響：不新增外部 Go 模組依賴、不更動前端既有建置產物（`frontend/dist/*`）；下游透過 `go-kittyd` 掛載的專案（如 `go-qkmj`）可獲得穩定的契約規格與無 goroutine 洩漏的連線生命週期。
