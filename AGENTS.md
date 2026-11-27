# AGENTS.md

Project instructions and workflow orchestration for `go-kittyd`.

## Workflow Orchestration (OpenSpec-Led Go TDD)

1. **Spec First**: All feature and behavior changes MUST start with an OpenSpec proposal and `tasks.md`. Do not write production code before the spec is approved.
2. **TDD Execution**: During OpenSpec `apply`, strictly follow `test-driven-development` (RED -> GREEN -> REFACTOR) for every task.
3. **Go Standards**:
   - Follow `use-modern-go` aligned with `go.mod`.
   - Apply `golang-testing`, `golang-design-patterns`, `golang-error-handling`, and `golang-concurrency`.
   - Every green verification MUST run `go test -race ./...` (or `make test-race`) — not just a single test file.
4. **Pre-Archive Gate**: Before archiving an OpenSpec change or opening a PR:
   - Run `make check` (`fmt-check`, `vet`, `lint`, `test-coverage`) and `GOWORK=off make check`.
   - Run `code-review-and-quality` (5-axes review: Correctness, Readability, Architecture, Security, Performance) against the full `git diff` and resolve all blocking (Critical / High) findings.
5. **Language Policy**:
   - OpenSpec artifacts (`proposal.md`, `design.md`, `specs/`, `tasks.md`) use Traditional Chinese (正體中文). Code identifiers and concise technical comments stay in English.
6. **Multi-Repo Workspace Discipline**:
   - Local cross-repo development may use the parent `go.work`, but NEVER commit local `replace` directives in `go.mod`.
   - Release/tag upstream dependencies bottom-up (`ginmill` -> `go-kittyd` -> downstream consumers) and verify `GOWORK=off make check` before archiving or tagging.

## Architecture Invariants (`go-kittyd`)

1. **Generic Adapter Invariant (Zero Business Logic)**:
   - MUST remain a reusable Web + WSS terminal adapter (usable by `go-qkmj`, telnet services, and other Go apps).
   - MUST NOT contain game-specific or downstream-specific logic; all backends integrate solely through `kittyd.Terminal` (`io.ReadWriteCloser` + `Resize(rows, cols int) error`) and `SessionFactory`.
2. **Frontend Assets & Compatibility**:
   - Default web terminal uses `@xterm/xterm` v6 (`FitAddon`, `Unicode11Addon`, `WebglAddon` with DOM fallback, `customGlyphs: true`, `rescaleOverlappingGlyphs: true`, `lineHeight: 1.0`) paired with offline embedded `Sarasa Fixed TC` (`unicode-range` WOFF2 chunks) for strict 2:1 CJK alignment and CJK IME reliability; alternative frontends remain swappable via `Config.Dist`.
   - Pre-built frontend assets (including offline webfont chunks) MUST be embedded via `go:embed` with zero external CDN dependencies so downstream Go consumers never require Node.js to build.
   - Any WebSocket control message change (e.g., `resize` JSON schema) MUST stay synchronized between frontend and backend and be documented in OpenSpec.
3. **Connection Lifecycle & Security Baseline**:
   - WebSocket origin checks MUST default to same-origin validation and remain configurable via `Config.CheckOrigin` (avoid unconditional allow-all defaults in production).
   - `http.Server` MUST configure `ReadHeaderTimeout`; `Resize` MUST validate bounds to prevent integer overflow.
   - Closing a WebSocket or terminal MUST cleanly terminate all read/write goroutines and child processes with zero leaks under `-race`.
4. **Ginmill Contract Stability**:
   - Preserve the clean `IKittyd` and `Features(IKittyd) *ginmill.Features` mounting contract.

## Verification Commands

- `make test` — Run all unit tests.
- `make test-race` — Run full test suite with Go race detector (`-race -count=1`).
- `make test-coverage` — Run tests with `-race` and generate coverage profile + per-function summary.
- `make coverage-check` — Verify total coverage meets `COVERAGE_MIN` (default `80%`).
- `make lint` — Run `golangci-lint` using `.golangci.yml`.
- `make check` — Run the complete pre-archive quality gate (`fmt-check`, `vet`, `lint`, `test-coverage`).
- `GOWORK=off make check` — Verify standalone build/test/lint without local `go.work`.
