# Design

## Context

`go-kittyd` 目前由兩個 Go 套件組成：
- `pkg/kittyd`（`kittyd.go`、`server.go`、`echo.go`）：核心轉接契約與伺服器實作，對外暴露 `Terminal`、`SessionFactory`、`Logger`、`Config`、`IKittyd`、`New`、`Features`、`Start`、`EchoTerminal` 與 `OSCommandTerminal`。
- `frontend`（`embed.go` + 預編譯 `dist/*`）：以 `go:embed dist/*` 提供內嵌 Ghostty WASM 前端資產的 `GetFileSystem() http.FileSystem`。

請見 [proposal.md](./proposal.md) 了解建立基準規格與修補既有缺口的背景。檢視現有程式碼後確認以下實作現況與限制：
1. `HandleWebsocket` 目前在 `wg.Wait()` 之後才透過 `defer` 關閉 `conn` 與 `term`；當其中一條 pump goroutine 結束時，另一條仍阻塞於 `term.Read` 或 `conn.ReadMessage`，造成連線無法收斂與 goroutine 洩漏。此外，`HandleWebsocket` 圈複雜度為 16（高於 `.golangci.yml` 門檻 15）、混用全域 `log.Printf` 與 `cfg.Logger.Printf`、未檢查 `conn.WriteMessage` 與 `term.Resize` 回傳錯誤，且以 `err != io.EOF` 取代 `errors.Is`。
2. `OSCommandTerminal.Resize` 目前以 `unsafe.Pointer` 直接呼叫 `syscall.SYS_IOCTL`（`TIOCSWINSZ`）並將 `int` 直接轉型 `uint16`，觸發 `gosec` `G103` 與 `G115`；然而模組已直接相依 `github.com/creack/pty`，可直接使用型別安全的 `pty.Setsize`。
3. `Start` 建立的 `http.Server` 未設定 `ReadHeaderTimeout`（`gosec G112`），且訊號迴圈內使用 `defer cancel()`（`gocritic deferInLoop`）並缺少 `defer signal.Stop(quit)`。
4. 目前總測試覆蓋率為 52.9%（`HandleWebsocket` 8.3%、`frontend.GetFileSystem` 0.0%、`OSCommandTerminal.Write` 0.0%），且無真實端對端 WebSocket 測試；`make lint` 回報 34 項問題。

## Goals / Non-Goals

**Goals:**
- 以單一能力 `web-terminal-adapter` 鎖定 `go-kittyd` 的既有行為契約與「後端無關、可插拔、零前端建置門檻」核心精神，維持 100% 公開 API 向後相容。
- 修正 `HandleWebsocket` 雙向串流的協同關閉與併發安全，確保在 `-race` 與真實端對端 WebSocket 測試下零 goroutine 洩漏。
- 移除 `unsafe.Pointer` 系統呼叫並補齊 `Resize` 邊界檢查、`http.Server` `ReadHeaderTimeout` 與訊號資源回收。
- 達成 `make check`、`make coverage-check`（覆蓋率 ≥ 80%）與 `GOWORK=off make check` 全部通過且 0 lint 問題。

**Non-Goals:**
- 不在此次基準規格中新增公開 API 欄位（例如可組態 `Config.CheckOrigin`）；現有 `upgrader` 行為維持原樣，將 Origin 安全政策擴充留待後續獨立 OpenSpec 變更處理，以確保基準變更不引入未預期行為差異。
- 不升級或重編譯 `frontend/` 的 `ghostty-web` 套件與 TypeScript 程式碼（如 `FitAddon`、CJK IME 支援），留待專屬前端演進變更處理。
- 不變更 `ginmill` 整合模式或路由路徑（`/ws`、`/dist/*filepath`、獨立模式 `/` → `/dist/`）。

## Decisions

### 1. `HandleWebsocket` 協同關閉與函式拆分
- **決策**：將 `HandleWebsocket` 拆分為「升級與工作階段初始化」與兩個專責內部輔助函式（`pumpTerminalToWS`、`pumpWSToTerminal`），並引入以 `sync.Once` 保護的協同關閉函式 `closeSession()`（同時關閉 `term` 與 `conn`），任一 pump 結束時立即觸發 `closeSession()`。同時以輔助函式取得有效記錄器（`cfg.Logger` 為 `nil` 時退回 `log.Default()`）並統一使用該記錄器取代全域 `log.Printf`。
- **理由**：
  - 當客戶端斷線時，`pumpWSToTerminal` 退出並呼叫 `closeSession()` 關閉 `term`，使阻塞於 `term.Read` 的 `pumpTerminalToWS` 立即收到錯誤／EOF 結束；反之當 `term` 先到達 `io.EOF` 時，`pumpTerminalToWS` 退出並關閉 `conn`，使阻塞於 `conn.ReadMessage` 的 `pumpWSToTerminal` 立即解除阻塞。
  - `gorilla/websocket.Conn.Close()` 可安全解除進行中的讀取呼叫；`sync.Once` 確保不重複關閉。
  - 拆分後 `HandleWebsocket` 圈複雜度大幅低於 15，並自然分離「資料透傳」與「控制訊息解析」職責。
- **替代方案**：使用 `context.WithCancel` 搭配 non-blocking polling → 需大幅改寫 `Terminal` 介面（破壞 `io.ReadWriteCloser` 相容性）或引入額外 read deadline 輪詢延遲，不如直接協同關閉 peer 簡潔且符合 Go `io.ReadWriteCloser` 慣例。

### 2. `OSCommandTerminal.Resize` 改用 `pty.Setsize` 與嚴格範圍驗證
- **決策**：驗證 `rows <= 0 || cols <= 0 || rows > math.MaxUint16 || cols > math.MaxUint16`，超出範圍時回傳具語意的錯誤（如 `fmt.Errorf("invalid terminal size: rows=%d, cols=%d", rows, cols)`）；合法時改呼叫 `pty.Setsize(t.ptmx, &pty.Winsize{Rows: uint16(rows), Cols: uint16(cols)})`，並移除 `"unsafe"` 匯入。
- **理由**：`github.com/creack/pty` 已是既有直接依賴，內建跨平台 `pty.Setsize` 實作，不需維護原始 `SYS_IOCTL` 與 `unsafe.Pointer`，同時徹底消除 `gosec` `G103`／`G115` 風險。
- **替代方案**：保留 `syscall.Syscall` 並加上 `//nolint:gosec` 忽略 → 違背安全基線且對跨平台維護不友善，故不採納。

### 3. `OSCommandTerminal.Close` 安全收尾
- **決策**：先關閉 `t.ptmx`；若 `t.cmd != nil && t.cmd.Process != nil`，呼叫 `t.cmd.Process.Kill()`，若錯誤為 `os.ErrProcessDone` 則視為正常已結束而不覆寫結果，最後等待 `t.cmd.Wait()` 並以適當錯誤語意回傳（如以 `errors.Join` 處理非預期關閉錯誤，同時不因 `echo` 等短命指令提前結束而誤報失敗）。
- **理由**：修正 `errcheck` 告警並避免程序尚未建立或已提前結束時發生 nil pointer 或誤報錯誤。

### 4. `Start` 的逾時防護與訊號資源回收
- **決策**：
  - 於 `http.Server` 明確設定 `ReadHeaderTimeout: 10 * time.Second`（消除 Slowloris 風險與 `gosec G112`，且不影響升級後的長連線 WebSocket）。
  - 於 `signal.Notify` 之後立即 `defer signal.Stop(quit)`，避免多次測試或呼叫時殘留 OS signal channel 訂閱。
  - 收到 `SIGINT`/`SIGTERM` 時直接呼叫獨立關閉步驟並在 `srv.Shutdown(ctx)` 後立即執行 `cancel()`（不使用迴圈內 `defer cancel()`）。
- **理由**：直接解決 `gocritic deferInLoop` 與 `gosec G112`，且完全保留原有訊號語意。

### 5. `Logger` 型別現代化與零破壞性相容
- **決策**：將 `Logger.Printf(format string, v ...interface{})` 更新為 `Printf(format string, v ...any)`。
- **理由**：在 Go 1.18+ 中 `any` 是 `interface{}` 的型別別名（type alias），編譯期與執行期完全等價，100% 維持下游相容並滿足 `modernize` linter。

### 6. 測試策略：真實端對端 WebSocket + 契約黑箱驗證
- **決策**：使用 `httptest.NewServer` 搭配既有直接依賴 `github.com/gorilla/websocket.DefaultDialer`，透過 `ginmill.Server` 掛載 `Features(New(cfg))` 進行真實端對端 WebSocket 測試，涵蓋：
  - 雙向 Binary 串流（以 `EchoTerminal` 與自訂轉換 `Terminal` 兩種實作驗證「後端無關可替換性」）。
  - JSON `resize` 控制訊息轉發、格式錯誤 JSON 與未知 `type` 忽略。
  - `SessionFactory` 回傳錯誤時的 Text 錯誤通知與關閉；`SessionFactory == nil` 時的安全中止。
  - 客戶端先關與終端先 EOF 兩種方向的協同關閉（驗證 `Terminal.Close()` 被呼叫且 handler 迅速返回不掛死）。
  - `frontend.GetFileSystem()` 開啟並讀取 `index.html` 的獨立測試（`frontend/embed_test.go`），以及 `OSCommandTerminal` 的 `Write`、`Resize`（合法與非法邊界值）、`Read`、`Close` 測試。
- **理由**：將覆蓋率從 52.9% 拉升至 ≥ 80%，同時讓規格中的每個 Scenario 都有對應的自動化測試在 `-race` 下保護。

## Risks / Trade-offs

- **[Risk] 既有測試 `TestStartSignals` 向自身進程發送 `SIGHUP`/`SIGTERM` 可能受競態或時序影響** → **Mitigation**: 補齊 `defer signal.Stop(quit)`、檢查 `os.FindProcess` 與 `Signal` 錯誤，並於 `-race -count=1` 反覆驗證穩定性。
- **[Risk] `OSCommandTerminal` 測試在無 PTY 權限的受限容器環境可能無法開啟 PTY** → **Mitigation**: 保留 `NewOSCommandTerminal` 失敗時針對環境限制的合理處理，並對不依賴外部 shell 的邊界測試（如無效 `Resize` 參數）做明確驗證；於本機 Linux 環境實測確認 PTY 測試實際執行通過而非被 skip。
- **[Risk] 預設 `upgrader.CheckOrigin` 目前仍回傳 `true`（允許任意來源）** → **Mitigation**: 明確列為本次基準規格的 Non-Goal（避免破壞既有消費者預設行為），並規劃於後續獨立安全強化 OpenSpec 變更中引入可組態 Origin 檢查機制（符合 `AGENTS.md` 安全基線）。
