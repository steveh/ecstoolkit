# Session Display Mode - Implementation Plan (Retrospective)

**Status:** Implemented (Documented Retrospectively)
**Originally Implemented:** Unknown
**Documented:** 2026-05-31
**Last Updated:** 2026-05-31

---

## Executive Summary

`DisplayMode` is a thin adapter that writes `ClientMessage` output payloads to `os.Stdout`. It is embedded in `Session` and exposed via `DisplayMessage(message.ClientMessage)` on both `Session` and the `ISessionTypeSupport` interface. Two paths lead to it: a background goroutine in `Session.OpenDataChannel` that drains a `displayMessages` channel (legacy no-handshake agents only), and direct calls from `ShellSession.ProcessStreamMessagePayload` (all modern agents). Port-session output bypasses `DisplayMessage` entirely, going through `WriteStream` to TCP/Unix sockets.

**Note:** This is a retrospective implementation plan created by analyzing the existing codebase.

---

## Goals

### Primary Goals

- Write incoming session output messages to stdout for operator display.
- Support a legacy code path where session type is detected from the first message rather than via the handshake protocol.

### Success Criteria

- [x] `DisplayMode.DisplayMessage` writes `ClientMessage` payload to stdout
- [x] `Session.OpenDataChannel` starts display goroutine to handle legacy first-message path
- [x] `ShellSession.ProcessStreamMessagePayload` calls `DisplayMessage` for output stream messages
- [x] `IDataChannel.GetDisplayMessages` provides the channel for the goroutine to drain
- [ ] Goroutine wraps `select` in a `for` loop to drain multiple messages
- [ ] `DisplayMode` accepts an injectable `io.Writer` instead of hardcoding `os.Stdout`
- [ ] `ShellSession` differentiates `StdErr` vs `Output` payload types
- [ ] Display goroutine has synchronised exit (WaitGroup in `Session.Close`)

---

## Current Architecture

### Key Components

| File | Role |
|---|---|
| `session/sessionutil/displaymode.go` | `DisplayMode` struct and `DisplayMessage` method — sole writer to `os.Stdout` on this path |
| `session/session.go:42–49` | Background goroutine: `select` on `ctx.Done()` or one message from `displayMessages` channel |
| `session/session.go:84–91` | `Session.DisplayMessage` — delegates to embedded `DisplayMode.DisplayMessage` |
| `session/isessiontypesupport.go:16` | `ISessionTypeSupport` interface — declares `DisplayMessage` as required |
| `datachannel/datachannel.go:111` | `displayMessages chan message.ClientMessage` (capacity 1) |
| `datachannel/datachannel.go:121` | `GetDisplayMessages() <-chan message.ClientMessage` |
| `datachannel/datachannel.go:566–583` | `firstMessageHandler` — only sender; fires on first output-stream message when `sessionType == ""` (legacy path) |
| `session/shellsession/shellsession.go:131` | `s.session.DisplayMessage(outputMessage)` — direct call from shell output handler (modern path) |
| `session/portsession/portsession.go:165` | Does NOT call `DisplayMessage`; calls `portSessionType.WriteStream()` instead |
| `datachannel/mocks/IDataChannel.go:117–159` | Mock for `GetDisplayMessages`; usable for testing |

### Data Flow

**Legacy path (no-handshake agent, `sessionType == ""`)**:
```
WebSocket message → datachannel firstMessageHandler
  → displayMessages channel (cap 1)
    → goroutine in Session.OpenDataChannel
      → Session.DisplayMessage
        → DisplayMode.DisplayMessage
          → fmt.Fprint(os.Stdout, string(payload))
```

**Modern shell-session path (all current agents)**:
```
WebSocket message → datachannel OutputStreamDataMessageHandlers
  → PortSession.ProcessStreamMessagePayload / ShellSession.ProcessStreamMessagePayload
    [ShellSession only] → s.session.DisplayMessage(outputMessage)
      → DisplayMode.DisplayMessage → os.Stdout
    [PortSession] → portSessionType.WriteStream → TCP/Unix socket (no DisplayMessage)
```

In the modern path the `displayMessages` channel is never written to; the goroutine in `OpenDataChannel` blocks on `select` for the entire session lifetime and exits only when the context is cancelled.

### Integration Points

| Subsystem | Detail |
|---|---|
| `datachannel` | Owns `displayMessages` channel; `firstMessageHandler` is sole sender |
| `session.Session` | Embeds `DisplayMode`; starts goroutine in `OpenDataChannel`; implements `ISessionTypeSupport.DisplayMessage` |
| `shellsession` | Direct caller of `session.DisplayMessage` — modern output display path |
| `portsession` | No `DisplayMessage` usage; fully independent I/O path |
| `executor` | Triggers goroutine via `sess.OpenDataChannel(ctx)`; same context passed to sub-type `SetSessionHandlers` |

---

## Implementation Details

### Phase 1: Core Functionality (COMPLETED)

- `DisplayMode` struct with `DisplayMessage` writing to `os.Stdout`
- `displayMessages` buffered channel in `DataChannel`
- `firstMessageHandler` as legacy session-type detection and display trigger
- Goroutine in `Session.OpenDataChannel` to drain the channel
- `ShellSession.ProcessStreamMessagePayload` calling `DisplayMessage` directly

### Phase 2: Enhancements (COMPLETED)

- `GetDisplayMessages` on `IDataChannel` interface for testability
- `DisplayMessage` on `ISessionTypeSupport` interface for plugin access

### Phase 3: Potential Improvements (NOT STARTED)

See Known Issues and Future Enhancements below.

---

## Key Technical Decisions

### Decision 1: Goroutine for legacy path, direct call for modern path

**Context:** Legacy SSM agents without handshake needed the first message to identify session type; that message also needed to be displayed. Modern agents use the handshake to set session type before any output arrives.
**Implementation:** `firstMessageHandler` sends to a channel only in the legacy case; the goroutine drains that channel. Modern shell sessions call `DisplayMessage` directly.
**Trade-offs:** The goroutine is dead code for all current agents. It exists as a compatibility shim with no removal criteria documented.

### Decision 2: `DisplayMessage` on `ISessionTypeSupport`

**Context:** Makes display capability available to all session-type plugins uniformly.
**Implementation:** `ISessionTypeSupport` requires `DisplayMessage`.
**Trade-offs:** Forces `PortSession` to carry the capability it never uses, coupling the interface to shell-session concerns.

---

## Current State

### What's Working

- Shell session output is displayed to stdout via `ShellSession.ProcessStreamMessagePayload` → `DisplayMessage`
- Legacy first-message display works for no-handshake agents via the goroutine path
- `GetDisplayMessages` mock exists for future test use

### Known Issues

1. **Goroutine handles at most one message** (`session.go:43–48`). Bare `select` with no `for` loop. A second message on `displayMessages` would either block the sender or be lost.
2. **Goroutine is dead code for all modern agents.** `firstMessageHandler` only sends when `sessionType == ""`. All current agents use handshake. The goroutine runs for the entire session lifetime doing nothing.
3. **`displayMessages` capacity-1 buffer + no drain loop = latent deadlock risk.** If `firstMessageHandler` fires twice (after a future refactor), the second send blocks inside the message-processing path.
4. **No synchronised goroutine exit.** `Session.Close()` does not wait for the display goroutine. Benign race on final stdout write.
5. **`DisplayMode` hardcodes `os.Stdout`** (`displaymode.go:28`). Cannot inject a writer; cannot test in isolation.
6. **`ShellSession` passes all payload types to `DisplayMessage`** (`shellsession.go:130–133`). `StdErr`, `Flag`, and other non-output payloads are written raw to stdout.
7. **`DisplayMessage` on `ISessionTypeSupport` is never called by `PortSession`** (`isessiontypesupport.go:16`). Interface is over-broad.

### Technical Debt

- Zero test files for `session/sessionutil/` display functionality
- No test for the display goroutine in `session_test.go`
- No documentation on the legacy/modern split in any code comment

---

## Future Enhancements

### High Priority

- [ ] Wrap `select` in `for` loop (`session.go:43`) — make goroutine a proper drain loop
- [ ] Inject `io.Writer` into `DisplayMode` — remove `os.Stdout` hardcoding (`displaymode.go:28`)
- [ ] Add `PayloadType` guard in `ShellSession.ProcessStreamMessagePayload` — route `StdErr` to `os.Stderr`, skip `Flag` payloads (`shellsession.go:130`)

### Medium Priority

- [ ] Add `sync.WaitGroup` to `Session` — `Close()` waits for display goroutine exit
- [ ] Add unit tests for `DisplayMode.DisplayMessage` with injectable writer
- [ ] Add unit test for display goroutine using `datachannel` mock's `GetDisplayMessages`
- [ ] Document the legacy vs modern display path split in code comments

### Low Priority / Nice to Have

- [ ] Evaluate removing the `displayMessages` channel and goroutine entirely if legacy agent support is not required
- [ ] Split `ISessionTypeSupport` to separate `DisplayMessage` from other session capabilities
- [ ] Add session output recording via `io.MultiWriter` once `io.Writer` injection is in place

---

## Testing

### Current Coverage

- None. No test files exist for `session/sessionutil/displaymode.go`.
- `session/session_test.go` does not exercise the display goroutine or `DisplayMessage`.
- The `IDataChannel` mock (`datachannel/mocks/IDataChannel.go:117–159`) implements `GetDisplayMessages` and could be used immediately.

### Testing Gaps

- `DisplayMode.DisplayMessage` with various payload types and an empty payload
- Goroutine exit on context cancellation
- Goroutine receives and displays exactly one message from the channel
- `ShellSession.ProcessStreamMessagePayload` with `StdErr` payload type (currently writes to stdout)

---

## Dependencies

### External Dependencies

- `os.Stdout` (hardcoded; see improvement 5)
- `fmt` for `Fprint`

### Internal Dependencies

- `message.ClientMessage` — carries `Payload []byte` and `PayloadType`
- `datachannel.IDataChannel.GetDisplayMessages` — provides the channel
- `session.ISessionTypeSupport` — interface that includes `DisplayMessage`
- `log.T` — logger passed to `DisplayMode`

---

## Notes

**Discovered Information:**
- The goroutine in `session.go:42–49` is a legacy compatibility shim. All current SSM/ECS agents use the handshake protocol, meaning `firstMessageHandler` never sends to `displayMessages` and the goroutine is effectively inert from the moment it starts.
- `ShellSession` is the only plugin that calls `DisplayMessage`; `PortSession` is entirely independent for I/O.
- `DisplayMode.DisplayMessage` writes `string(message.Payload)` directly — no framing, no newline enforcement. Terminal output correctness depends entirely on the agent sending well-terminated payloads.

**Retrospective Assessment:**
- The two-path design (goroutine + direct call) is confusing without documentation. A comment in `OpenDataChannel` explaining the legacy/modern split would significantly reduce confusion.
- The `io.Writer` hardcoding and missing `for` loop are the highest-value fixes: they unlock testability and eliminate the one-shot goroutine limitation.

---

*This retrospective plan was created by analyzing existing code. Use `/start-feature session-display-mode` to begin making improvements.*
