# Terminal Raw Mode & Resize - Context & Decisions

**Last Updated:** 2026-05-31
**Current Phase:** Retrospective Documentation
**Status:** Documented (Existing Feature)

---

## Quick Status

**What's Done:**
- Feature fully implemented (existing code)
- Retrospective documentation created

**What's Next:**
- Review for potential improvements (see implementation.md)

**Blockers:**
- None

---

## Key Files

- `session/shellsession/shellsession.go:76–127` — `SetSessionHandlers`: raw mode lifecycle, errgroup launch
- `session/shellsession/shellsession.go:168–210` — `handleTerminalResize`: 500 ms polling loop
- `session/shellsession/shellsession.go:212–233` — `getTerminalSize`: ioctl wrapper with `300×100` fallback
- `session/shellsession/ctxio.go` — `ctxReader`: context-cancellable stdin reader (goroutine-per-read)
- `message/types.go:96–100` — `SizeData{Cols, Rows uint32}`
- `executor/executor.go:223` — only call site of `SetSessionHandlers`

---

## Important Decisions

**Polling vs SIGWINCH:** Resize is detected by polling at 500 ms intervals rather than handling SIGWINCH. This avoids platform-conditional code but introduces up to 500 ms lag and misses sub-500 ms resize events.

**`defer term.Restore` before `MakeRaw`:** The restore defer is registered before entering raw mode, ensuring the terminal is restored even on panic. However, errgroup goroutines are started before `MakeRaw` is called (lines 104–116 vs 118), creating a brief cooked-terminal window.

**`terminalSizer` injection:** `term.GetSize` requires a real tty; injecting `TerminalSizer func(fd int) (int, int, error)` as a struct field enables unit tests without a tty.

**`ctxReader` goroutine-per-read:** Each `ctxReader.Read` spawns a goroutine to unblock stdin via a channel/select. The goroutine is stranded when context is cancelled because stdin cannot be closed to unblock it. One leaked goroutine accumulates per cancelled read.

---

## Gotchas & Learnings

**`SizeData` sent unencrypted:** `datachannel.SendInputDataMessage` only encrypts `message.Output` payloads. `message.Size` payloads are sent in plaintext even when KMS is active.

**`getTerminalSize` fallback is silent:** On ioctl error the function logs and returns `300×100` without propagating the error. The caller (`handleTerminalResize`) compares against the stored `s.SizeData`; on first poll (when `s.SizeData` is zero) it sends `300×100` to the agent unconditionally.

**`handleTerminalResize` error terminates the session:** If `SendInputDataMessage` fails during resize, the goroutine returns an error that cancels the errgroup, ending all sibling goroutines (keyboard input, signal handler). A transient send failure is fatal to the session.

**`ResizeSleepInterval` is exported:** Tests and callers can override the poll interval. The constant is `500ms` in production.

---

*This context file was created retrospectively by analyzing existing code.*
