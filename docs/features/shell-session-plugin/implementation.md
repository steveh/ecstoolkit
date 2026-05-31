# Shell Session Plugin - Implementation Plan (Retrospective)

**Status:** Implemented (Documented Retrospectively)
**Originally Implemented:** Unknown
**Documented:** 2026-05-31
**Last Updated:** 2026-05-31

---

## Executive Summary

The shell session plugin provides the interactive terminal experience over an SSM data channel. It switches the local terminal to raw mode, forwards keystrokes and control signals to the remote agent, receives and displays output, and sends terminal resize events when the local window dimensions change.

It implements `session.ISessionPlugin` and is selected when `OpenDataChannel` returns session type `"Standard_Stream"` (`config.ShellPluginName`).

**Note:** This is a retrospective implementation plan created by analyzing the existing codebase. The feature has already been implemented.

---

## Goals

### Primary Goals
- Forward raw keystrokes from local stdin to the remote shell agent via the data channel
- Display bytes received from the agent on local stdout
- Propagate terminal resize events to the remote agent's PTY
- Forward OS control signals (SIGINT, SIGQUIT, SIGTSTP) as their byte equivalents
- Restore terminal state (raw→cooked) on session end, even if the session ends with an error

### Success Criteria
- [x] Raw-mode terminal I/O for the lifetime of the session
- [x] Terminal state restored via `defer` after session end
- [x] Resize events sent when local terminal dimensions change
- [x] SIGINT, SIGQUIT, SIGTSTP forwarded to remote shell
- [x] Compile-time interface assertion (`var _ ISessionPlugin = (*ShellSession)(nil)`)
- [x] Graceful shutdown when data channel sends `channel_closed` message
- [ ] SIGWINCH-driven resize (currently polling every 500ms)
- [ ] Full test coverage for `SetSessionHandlers`, `handleKeyboardInput`, `Stop`

---

## Current Architecture

### Key Components

| File | Role |
|---|---|
| `session/shellsession/shellsession.go` | Core struct and all I/O loop logic; `NewShellSession`, `SetSessionHandlers`, `handleKeyboardInput`, `handleTerminalResize`, `Stop`, `ProcessStreamMessagePayload`, `Name` |
| `session/shellsession/ctxio.go` | `ctxReader`: context-cancellable wrapper around any `io.Reader` |
| `session/shellsession/shellsession_test.go` | Unit tests (6 test functions) |
| `session/isessionplugin.go` | `ISessionPlugin` interface the plugin satisfies |
| `session/sessionutil/controlsignals.go` | `ControlSignals` slice and `SignalsByteMap` (SIGINT→`\003`, SIGQUIT→`\x1c`, SIGTSTP→`\032`) |
| `config/config.go` | `ShellPluginName = "Standard_Stream"` |

### Data Flow

**Outbound (local keystrokes → remote agent):**
```
os.Stdin
  └─ ctxio.ctxReader.Read (goroutine in handleKeyboardInput)
       └─ sess.SendInputDataMessage(message.Output, bytes)
            └─ datachannel → WebSocket frame
```

**Inbound (agent output → local stdout):**
```
datachannel.listen
  └─ ProcessStreamMessagePayload(clientMessage)
       └─ sess.DisplayMessage → os.Stdout
```

**Resize:**
```
handleTerminalResize (poll every 500ms)
  └─ term.GetSize → if changed: json.Marshal(SizeData) → SendInputDataMessage(message.Size, …)
```

**Signals:**
```
os/signal.Notify → signals chan
HandleControlSignals (select loop)
  └─ SignalsByteMap[sig] → SendInputDataMessage(message.Output, []byte{byteVal})
```

**Teardown:**
```
datachannel.handleChannelClosedMessage
  └─ registered stop handler → Stop() → sess.Close() then s.shutdown()
       └─ errgroup context cancelled → all 3 goroutines exit
       └─ defer term.Restore restores terminal state
```

### Integration Points

**Constructed by:** `executor/executor.go` after `session.OpenDataChannel` returns `"Standard_Stream"`

**Registered handlers (via `NewShellSession`):**
- `RegisterOutputStreamHandler(ProcessStreamMessagePayload, isSessionSpecific=true)` — data channel withholds ACKs until ready
- `RegisterStopHandler(Stop)` — called when `channel_closed` arrives
- `RegisterIncomingMessageHandler(noop)` — placeholder

**Calls on session interface:**
- `sess.SendInputDataMessage` — keystrokes, signals, resize
- `sess.DisplayMessage` — agent output → stdout
- `sess.Close` — teardown

---

## Implementation Details

### Phase 1: Core Functionality (COMPLETED)

- `ShellSession` struct with `session ISessionTypeSupport`, logger, context-cancel (`shutdown`), and injected `terminalSizer`
- `NewShellSession` registers the three data channel handlers
- `SetSessionHandlers` saves terminal state, launches three goroutines via `errgroup`, applies raw mode, blocks on `Wait`
- `ProcessStreamMessagePayload` proxies inbound bytes to `sess.DisplayMessage`
- `Stop` closes data channel then cancels context

### Phase 2: Enhancements (COMPLETED)

- `ctxio.ctxReader` to make blocking stdin reads context-cancellable
- `handleTerminalResize` polling with injected `terminalSizer` for testability
- `HandleControlSignals` using `sessionutil.ControlSignals` and `SignalsByteMap`
- Compile-time interface assertion
- 6 unit tests covering name, init, resize, size payload, control signal, stream payload

### Phase 3: Potential Improvements (NOT STARTED)

See Future Enhancements section.

---

## Key Technical Decisions

### Decision 1: errgroup for goroutine lifecycle
**Context:** Three goroutines (resize, signals, keyboard) need to all exit when any one fails or when the data channel is closed.
**Implementation:** `errgroup.WithContext`; any goroutine returning non-nil cancels the shared context; `Stop()` calls `s.shutdown()` which cancels the same context.
**Trade-offs:** Clean shutdown coordination; error from one goroutine propagates to the caller of `SetSessionHandlers`. The errgroup context is a child of the caller's context, so the caller can also trigger cancellation.

### Decision 2: Polling-based resize detection
**Context:** `SIGWINCH` is the POSIX standard for terminal resize notification.
**Implementation:** Polls `term.GetSize` every 500ms from inside a `select default:` arm; sends a `SizeData` message only when dimensions change.
**Trade-offs:** Works on all platforms without signal handling complexity. Downside: up to 500ms resize latency; 500ms sleep inside `default:` means context cancellation is delayed by up to 500ms; not CPU-free (tight loop).

### Decision 3: ctxReader for stdin cancellation
**Context:** `os.Stdin.Read` on a real TTY blocks indefinitely; there is no way to set a deadline on a terminal file descriptor portably.
**Implementation:** Each `Read` call spawns a goroutine that calls the underlying reader. The outer `Read` selects on either the goroutine's result channel or `ctx.Done()`. The goroutine's channel is buffered(1) so the goroutine can always complete without blocking if the caller already returned via `ctx.Done()`.
**Trade-offs:** Allows clean context-based cancellation of the keyboard loop. Known limitation: the spawned goroutine leaks after cancellation — it remains blocked on stdin until the process exits or more stdin arrives. This is acceptable for a CLI tool but precludes clean shutdown in tests or embedded use.

### Decision 4: Raw mode applied after goroutines start
**Context:** `term.MakeRaw` must be called before stdin can deliver individual keystrokes.
**Implementation:** Goroutines are started first (they immediately block), then raw mode is applied.
**Trade-offs:** Harmless in practice. In a theoretical race the keyboard goroutine could start reading cooked stdin, but it blocks on `ctxReader.Read` which blocks on the underlying read immediately — no cooked data is produced before raw mode is set.

### Decision 5: Injected terminalSizer
**Context:** `term.GetSize` cannot be called in tests without a real TTY.
**Implementation:** `terminalSizer func(fd int) (width, height int, err error)` field, defaulting to `term.GetSize`, replaceable in tests.
**Trade-offs:** Enables deterministic resize tests without a real terminal.

---

## Current State

### What's Working
- Full raw-mode interactive terminal session
- Terminal state restoration on session end (including panics via `defer`)
- Resize detection and forwarding
- SIGINT, SIGQUIT, SIGTSTP forwarding
- Graceful shutdown via errgroup and registered stop handler

### Known Issues
- `Stop()` calls `sess.Close()` before `s.shutdown()`: the keyboard goroutine may attempt `SendInputDataMessage` on a closed channel in the window between the two calls, producing a spurious error log
- `handleTerminalResize` uses `select default:` with a 500ms sleep rather than `time.After`, so context cancellation is delayed by up to 500ms
- `signal.Notify` in `TestHandleControlSignals` is never stopped, leaking the signal registration after the test

### Technical Debt
- Goroutine leak per cancelled stdin read in `ctxio.ctxReader` — unavoidable without OS-level non-blocking terminal support
- SIGWINCH not handled; polling compensates at the cost of latency and efficiency
- `ctxReader` is unexported; duplicating its pattern in `portsession` would be necessary — should be extracted to a shared utility package
- `ctxReader.Read` allocates a `buf2` on every call (1000 allocations/second at 1ms cycle)
- 1ms rate limiter in `handleKeyboardInput` is not tied to data channel backpressure; can cause silent message drops under load

---

## Future Enhancements

### High Priority
- [ ] Fix `Stop()` ordering: cancel context first, then close data channel, to prevent spurious `SendInputDataMessage` errors
- [ ] Replace `select default:` with `time.After`/`time.Ticker` in `handleTerminalResize` for immediate context-cancel response

### Medium Priority
- [ ] Add `SIGWINCH` handling to replace or supplement the 500ms resize poll
- [ ] Extract `ctxReader` to `util/ctxio` so `portsession` and future plugins can reuse it
- [ ] Reduce per-read allocation in `ctxReader` by caching `buf2` on the struct

### Low Priority / Nice to Have
- [ ] Stop signal registration in test (`signal.Stop` / `signal.Reset`) to prevent test pollution
- [ ] Add `SetSessionHandlers` test with a mocked TTY (using `os.Pipe` or `pty` library)
- [ ] Add `handleKeyboardInput` test with injected stdin
- [ ] Test `Stop()` directly
- [ ] Test `getTerminalSize` zero-size guard and error-fallback paths

---

## Testing

### Current Coverage
6 test functions in `shellsession_test.go`:
- `TestName` — `Name()` returns `"Standard_Stream"`
- `TestInitialize` — `NewShellSession` registers 3 handlers on data channel
- `TestHandleControlSignals` — SIGINT → `SendInputDataMessage`; tests only SIGINT
- `TestSendInputDataMessageWithPayloadTypeSize` — sends `Size` payload through real `DataChannel` with mock WebSocket
- `TestTerminalResizeWhenSessionSizeDataIsNotEqualToActualSize` — resize detection with injected `terminalSizer`; uses `time.Sleep(1s)` for bounding (non-deterministic)
- `TestProcessStreamMessagePayload` — returns `(true, nil)`; does not verify stdout

### Testing Gaps
- `SetSessionHandlers` — requires TTY; not tested
- `handleKeyboardInput` — stdin injection not done
- `Stop` — not directly tested
- `ctxio.ctxReader` — context-cancel path not tested; underlying-reader error not tested
- `getTerminalSize` zero-size guard (`ErrZeroWidthOrHeight`) — not tested
- `getTerminalSize` error fallback (returns `defaultWidth=300, defaultHeight=100`) — not tested
- Resize "no change" branch — not tested
- SIGQUIT and SIGTSTP signal forwarding — not tested (only SIGINT)

---

## Dependencies

### External Dependencies
- `golang.org/x/term` — `GetState`, `MakeRaw`, `Restore`, `GetSize`
- `golang.org/x/sync/errgroup` — goroutine lifecycle coordination
- `os/signal` — process-wide signal delivery

### Internal Dependencies
- `session.ISessionPlugin` — interface this plugin implements
- `session.ISessionTypeSupport` — narrowed interface stored on struct (provides `SendInputDataMessage`, `DisplayMessage`, `Close`, `RegisterOutputStreamHandler`, `RegisterStopHandler`, `RegisterIncomingMessageHandler`)
- `session/sessionutil.ControlSignals`, `SignalsByteMap` — signal byte mapping
- `config.ShellPluginName` — plugin name constant
- `message.Output`, `message.Size` — payload type constants
- `message.SizeData` — resize payload struct
- `util.SafeUint32` — safe int→uint32 conversion for terminal dimensions

---

## Notes

**Discovered Information:**
- The `ctxReader` goroutine-leak design is a deliberate trade-off: true non-blocking reads on a TTY are not portably achievable in Go without CGo or OS-specific syscalls
- LF→CR translation (`\n`→`\r`) happens in `datachannel.SendInputDataMessage`, not here — a shell concern leaking into the transport layer (documented under `data-channel-streaming`)
- `portsession` (`standardstreamforwarding.go`) also implements a shell-like session type (`"Standard_Stream"`) but with different I/O plumbing; the two are mutually exclusive at runtime based on `IPortSession.IsStreamForward`

**Retrospective Assessment:**
- The errgroup-based goroutine lifecycle is well-designed and easy to follow
- The injected `terminalSizer` is a good seam for testability
- SIGWINCH omission and the `Stop` ordering issue are the most impactful correctness gaps
- `ctxReader` is the most reusable unextracted utility in the codebase

---

*This retrospective plan was created by analyzing existing code. Use `/start-feature shell-session-plugin` to begin making improvements.*
