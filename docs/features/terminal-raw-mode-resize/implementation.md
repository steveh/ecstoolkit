# Terminal Raw Mode & Resize - Implementation Plan (Retrospective)

**Status:** Implemented (Documented Retrospectively)
**Originally Implemented:** Unknown
**Documented:** 2026-05-31
**Last Updated:** 2026-05-31

---

## Executive Summary

This feature manages two tightly coupled concerns inside `ShellSession.SetSessionHandlers`: (1) placing the local terminal into raw mode for the duration of the session and restoring it on exit, and (2) polling terminal dimensions every 500 ms and forwarding any change to the remote agent as a `SizeData` JSON message over the data channel. Both mechanisms are active only during interactive shell sessions.

**Note:** This is a retrospective implementation plan created by analyzing the existing codebase. The feature has already been implemented.

---

## Goals

### Primary Goals

- Activate terminal raw mode so keystrokes are forwarded byte-for-byte without local echo or line buffering.
- Reliably restore the terminal to its original state on session end (normal exit, error, or panic).
- Detect terminal window resizes and notify the remote agent so the remote PTY adjusts its dimensions.

### Success Criteria

- [x] Terminal state captured with `term.GetState` before raw mode activation
- [x] `term.Restore` registered via `defer` immediately after `GetState`
- [x] `term.MakeRaw` called to activate raw mode
- [x] Resize polling loop runs in an errgroup goroutine, exits on context cancellation
- [x] Dimension change detected by comparing against last-sent `SizeData`; only sends on change
- [x] `SizeData` JSON-encoded and sent via `SendInputDataMessage(message.Size, ...)`
- [x] `terminalSizer` injected for testability
- [ ] SIGWINCH handler for event-driven resize (currently polling-only)
- [ ] `ctxReader` goroutine leak fixed in `ctxio.go`
- [ ] Raw mode activation ordered before goroutines start (or at minimum documented)
- [ ] `time.Ticker` used instead of `time.Sleep` for stable poll interval

---

## Current Architecture

### Key Components

| File | Role |
|---|---|
| `session/shellsession/shellsession.go:76–127` | `SetSessionHandlers` — raw mode lifecycle + errgroup launch |
| `session/shellsession/shellsession.go:168–210` | `handleTerminalResize` — polling loop |
| `session/shellsession/shellsession.go:212–233` | `getTerminalSize` — ioctl wrapper with fallback |
| `session/shellsession/shellsession.go:49,56` | `TerminalSizer` type alias; wired to `term.GetSize` at construction |
| `session/shellsession/ctxio.go` | `ctxReader` — context-cancellable blocking stdin reader |
| `message/types.go:96–100` | `SizeData{Cols, Rows uint32}` struct |
| `message/types.go:1–22` | `PayloadType` constants: `message.Size`, `message.Output` |
| `util/safe.go:19–29` | `SafeUint32` — safe `int` → `uint32` conversion |
| `executor/executor.go:223` | Only call site of `SetSessionHandlers` |

### Data Flow

**Raw mode:**

```
SetSessionHandlers called
  → term.GetState(stdin.Fd())       [capture original state]
  → defer term.Restore(...)         [restore on any return]
  → errgroup.WithContext(ctx)
  → spawn goroutines
  → term.MakeRaw(stdin.Fd())        [enter raw mode]
  → eg.Wait()                       [block until all goroutines done]
  → defer fires → term.Restore
```

**Resize polling:**

```
handleTerminalResize (goroutine)
  loop:
    select ctx.Done → return nil
    default:
      getTerminalSize()
        → s.terminalSizer(stdin.Fd())   [term.GetSize → ioctl TIOCGWINSZ]
        → on error: log + return 300×100 fallback
        → on zero dims: return ErrZeroWidthOrHeight
      if rows/cols changed vs s.SizeData:
        s.SizeData = {Cols, Rows}
        json.Marshal(SizeData)
        s.session.SendInputDataMessage(message.Size, payload)
          → DataChannel.SendInputDataMessage
          → no encryption for Size payloads
          → ClientMessage assembled, binary-serialised
          → WebSocket binary frame sent
          → buffered for retransmit
      time.Sleep(500ms)
```

### Integration Points

- `golang.org/x/term` — `GetState`, `MakeRaw`, `Restore`, `GetSize`.
- `message.Size` payload type — received and acted on by remote SSM agent to resize its PTY.
- `datachannel.SendInputDataMessage` — carries the JSON-encoded `SizeData` as an `input_stream_data` frame (unencrypted).
- `errgroup` — context cancellation from any sibling goroutine (keyboard, signal handler) exits the resize loop.

---

## Implementation Details

### Phase 1: Core Functionality (COMPLETED)

Raw mode captured and deferred restore. `handleTerminalResize` polling loop with 500 ms sleep. `terminalSizer` injected at construction to allow test doubles.

### Phase 2: Enhancements (COMPLETED)

`SizeData` change detection — compares against last-sent value to avoid redundant sends. Error fallback in `getTerminalSize` logs and substitutes `300×100` so the loop keeps running when stdin is not a tty.

### Phase 3: Potential Improvements (NOT STARTED)

See Future Enhancements below.

---

## Key Technical Decisions

### Decision 1: Polling at 500 ms rather than SIGWINCH

**Context:** Cross-platform simplicity; SIGWINCH is Linux/macOS-specific.
**Implementation:** `time.Sleep(ResizeSleepInterval)` at the bottom of the loop.
**Trade-offs:** Up to 500 ms lag between resize and remote PTY update. Resize events reversed within the window are silently missed. A SIGWINCH handler would give immediate response but requires platform-conditional compilation or build tags.

### Decision 2: `defer term.Restore` immediately after `GetState`

**Context:** Ensures terminal is restored even if subsequent code panics or returns early.
**Implementation:** `defer term.Restore(os.Stdin.Fd(), oldState)` at line 89, before `MakeRaw`.
**Trade-offs:** Goroutines start before `MakeRaw` is called (lines 104–116 vs 118), creating a brief window where goroutines run against a cooked terminal. Functionally benign in practice but the ordering is subtle.

### Decision 3: Injected `terminalSizer` function

**Context:** `term.GetSize` requires a real tty file descriptor; tests run without a tty.
**Implementation:** `TerminalSizer func(fd int) (int, int, error)` field on `ShellSession`, wired to `term.GetSize` at construction.
**Trade-offs:** Enables unit tests. The injection site is the constructor; no other session type needs this pattern.

### Decision 4: `ctxReader` for keyboard input

**Context:** `os.Stdin.Read` blocks indefinitely; context cancellation needs to interrupt it.
**Implementation:** `ctxio.go` wraps `bufio.Reader` in a goroutine-per-read pattern: each `Read` spawns a goroutine that reads from the underlying reader and sends the result to a channel; the outer `Read` selects between the channel and `ctx.Done()`.
**Trade-offs:** Correct cancellation semantics, but the goroutine spawned for each read is stranded when context is cancelled (stdin is a blocking fd and cannot be unblocked without closing it). One leaked goroutine per cancelled read; accumulates if the keyboard loop is tight.

---

## Current State

### What's Working

- Terminal raw mode entered and restored reliably on all documented exit paths.
- Resize events delivered to remote agent within 500 ms of occurrence.
- Change detection prevents redundant `SizeData` messages.
- `terminalSizer` injection makes the resize path fully testable.
- `SizeData` is correctly unencrypted (size metadata does not need KMS protection).

### Known Issues

1. **No SIGWINCH handler** — resize detection is polling-only. Events faster than 500 ms are missed. Lag is up to 500 ms. Fix: add `signal.Notify` for `syscall.SIGWINCH` and trigger an immediate dimension check on signal receipt.

2. **`ctxReader` goroutine leak** (`ctxio.go:24–44`) — each `Read` call spawns a goroutine that blocks on `r.r.Read`. When context is cancelled and the outer `Read` returns early, the inner goroutine remains blocked until the next stdin byte. Over many session cancellations (or a tight read loop with many small cancelled reads), goroutines accumulate. Fix: close stdin or use a pipe to unblock the goroutine, or restructure to reuse a single reader goroutine per session.

3. **Goroutines start before raw mode activated** (`SetSessionHandlers:104–118`) — `handleTerminalResize`, `HandleControlSignals`, and `handleKeyboardInput` all start while the terminal is still in cooked mode. The window is small and benign in practice, but raw mode should ideally be activated before spawning the goroutines that depend on it.

4. **`getTerminalSize` error silently substitutes `300×100`** (`shellsession.go:180–184`) — transient ioctl failures (e.g. stdin redirected) cause the agent to receive a hardcoded `300×100` terminal size. This is sent once (when `s.SizeData` is zero-valued at start), then never again. Non-interactive environments silently get the wrong terminal size.

5. **Race on `s.SizeData`** (`shellsession.go:40`) — `SizeData` is an exported struct field read and written in `handleTerminalResize` without synchronisation. Not a race in normal operation (only that goroutine touches it post-construction), but the exported field is unsynchronised against external reads.

6. **`time.Sleep` instead of ticker** (`shellsession.go:207`) — if `SendInputDataMessage` is slow, the effective poll rate is `500ms + send latency`. A `time.Ticker` would maintain a stable 500 ms interval.

7. **`handleTerminalResize` send error terminates session** (`shellsession.go:202`) — a `SendInputDataMessage` error causes the goroutine to return an error, which cancels the errgroup context and tears down the keyboard goroutine and signal handler too. A transient WebSocket send failure during resize ends the session entirely.

### Technical Debt

- No test for `getTerminalSize` error fallback path.
- No test for zero-dimension rejection (`ErrZeroWidthOrHeight`).
- No test for `handleTerminalResize` when no change is detected.
- No test for `handleTerminalResize` send error path.
- Raw mode lifecycle cannot be unit-tested without a real tty.
- `ctxReader` goroutine leak is untested and undocumented.

---

## Future Enhancements

### High Priority

- [ ] Add SIGWINCH handler in `handleTerminalResize` (or a separate goroutine) to trigger immediate resize on window change, reducing lag from 500 ms to near-instant.
- [ ] Fix `ctxReader` goroutine leak in `ctxio.go` — restructure to use a single reader goroutine per session lifetime, or close stdin on context cancellation to unblock the inner read.

### Medium Priority

- [ ] Move `term.MakeRaw` call before starting errgroup goroutines in `SetSessionHandlers` to eliminate the cooked-terminal window.
- [ ] Replace `time.Sleep` with `time.NewTicker` in `handleTerminalResize` for a stable poll interval under load.
- [ ] Return an error from `getTerminalSize` fallback path to the caller rather than silently substituting `300×100`; let the caller decide whether to continue.
- [ ] Add tests for `getTerminalSize` error fallback, zero-dimension rejection, no-change no-send, and send-error teardown.

### Low Priority

- [ ] Unexport `SizeData` field or add a mutex to protect concurrent reads.
- [ ] Add a comment explaining why `MakeRaw` is called after goroutine start (ordering rationale).

---

## Testing

### Current Coverage

| Scenario | Test |
|---|---|
| Resize detected and `SizeData` message sent | `TestTerminalResizeWhenSessionSizeDataIsNotEqualToActualSize` (`shellsession_test.go:153`) |
| `SendInputDataMessage` with `message.Size` | `TestSendInputDataMessageWithPayloadTypeSize` (`shellsession_test.go:121`) |
| `handleTerminalResize` — no change, no send | Not tested |
| `getTerminalSize` error + fallback | Not tested |
| Zero-dimension rejection | Not tested |
| Send error → errgroup teardown | Not tested |
| Raw mode enter/restore | Not tested (requires real tty) |
| `ctxReader` goroutine leak | Not tested |

### Testing Gaps

The resize path is tested for the happy path only. All error paths, the no-change path, and the goroutine-lifecycle paths are untested.

---

## Dependencies

### External Dependencies

- `golang.org/x/term` — `GetState`, `MakeRaw`, `Restore`, `GetSize`.
- `golang.org/x/sync/errgroup` — goroutine group with context cancellation.

### Internal Dependencies

- `message` — `SizeData`, `message.Size` payload type.
- `datachannel` — `SendInputDataMessage`.
- `util` — `SafeUint32`.
- `session/sessionutil` — `ControlSignals` (no SIGWINCH present).

---

## Notes

**Discovered Information:**

- `SizeData` messages are sent unencrypted even when KMS encryption is active — the `SendInputDataMessage` implementation only encrypts `message.Output` payloads (`datachannel.go:214`).
- The `terminalSizer` injection pattern is the only place in the codebase where a stdlib function is injected as a struct field for testability; it could serve as a template for similar test-seam patterns elsewhere.
- `ResizeSleepInterval` is an exported constant, enabling callers to override the poll interval in tests.

**Retrospective Assessment:**

- The raw-mode lifecycle is robust (defer-based restore, covers panics).
- The polling-based resize is functional but suboptimal; SIGWINCH would be a straightforward improvement.
- The `ctxReader` goroutine leak is the most significant unresolved issue shared with `shell-session-plugin`.

---

*This retrospective plan was created by analyzing existing code. Use `/start-feature terminal-raw-mode-resize` to begin making improvements.*
