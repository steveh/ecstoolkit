# OS Signal Session Control - Implementation Plan (Retrospective)

**Status:** Implemented (Documented Retrospectively)
**Originally Implemented:** Unknown
**Documented:** 2026-05-31
**Last Updated:** 2026-05-31

---

## Executive Summary

This feature translates OS signals (SIGINT, SIGQUIT, SIGTSTP) received by the client process into session-level actions: either forwarding the signal as raw bytes to the remote agent (shell sessions) or terminating the session (port-forwarding sessions). An agent-version gate in basic port forwarding selects between sending a `TerminateSession` data-channel flag (modern agents) and calling the SSM `TerminateSession` API directly (legacy agents).

**Note:** This is a retrospective implementation plan created by analyzing the existing codebase. The feature has already been implemented.

---

## Goals

### Primary Goals

- Intercept OS signals during active sessions so they have well-defined semantics instead of killing the client process.
- For shell sessions: proxy control bytes to the remote PTY so the remote shell responds (e.g., Ctrl+C sends `\003`).
- For port-forwarding sessions: cleanly tear down the session on interrupt.

### Success Criteria

- [x] SIGINT, SIGQUIT, SIGTSTP caught via `signal.Notify` in each session type
- [x] Shell session forwards control bytes to remote agent over data channel
- [x] Basic port forwarding terminates session with version-gated shutdown path
- [x] Mux port forwarding terminates session via `TerminateSession` flag
- [x] Signal handler goroutine exits on context cancellation
- [ ] `signal.Stop` called on return to prevent signal channel leak
- [ ] `BasicPortForwarding.HandleControlSignals` returns after handling the first signal (does not loop)
- [ ] SIGTSTP excluded from port-session signal registration or documented as intentional teardown trigger
- [ ] Tests for `BasicPortForwarding` and `MuxPortForwarding` signal paths

---

## Current Architecture

### Key Components

| File | Role |
|---|---|
| `session/sessionutil/controlsignals.go` | Signal constants: `ControlSignals []os.Signal` and `SignalsByteMap map[os.Signal]byte` |
| `session/shellsession/shellsession.go:149–165` | Shell handler — signal → byte → `SendInputDataMessage` |
| `session/portsession/basicportforwarding.go:154–187` | Basic port handler — version-gated shutdown |
| `session/portsession/muxportforwarding.go:205–229` | Mux port handler — unconditional flag-path shutdown |
| `session/portsession/standardstreamforwarding.go:67–69` | Standard stream stub — no-op |
| `session/portsession/portsession.go:126–133` | Launch site: `HandleControlSignals` in errgroup goroutine |
| `session/shellsession/shellsession.go:101–111` | Launch site: `HandleControlSignals` in errgroup goroutine |
| `session/isessionsubtypesupport.go:14` | Interface: `HandleControlSignals(ctx context.Context) error` |
| `session/session.go:59–72` | `TerminateSession` — calls SSM `TerminateSession` API |
| `version/versionvalidator.go:20–23` | `DoesAgentSupportTerminateSessionFlag` — compares against `"2.3.722.0"` |
| `config/config.go:57–58` | Version threshold constant |

### Data Flow

**Shell session path:**

```
OS → SIGINT/SIGQUIT/SIGTSTP
  → signal.Notify channel
  → lookup byte in SignalsByteMap
  → SendInputDataMessage(Output, []byte{b})
  → data channel → remote agent PTY
```

**Basic port-forwarding path (modern agent, version > 2.3.722.0):**

```
OS → SIGINT/SIGQUIT/SIGTSTP
  → signal.Notify channel
  → DoesAgentSupportTerminateSessionFlag(agentVersion) → true
  → SendFlag(TerminateSession)   [data channel flag, type=2]
  → Stop()                        [closes local TCP listener]
```

**Basic port-forwarding path (legacy agent, version ≤ 2.3.722.0):**

```
OS → SIGINT/SIGQUIT/SIGTSTP
  → signal.Notify channel
  → DoesAgentSupportTerminateSessionFlag(agentVersion) → false
  → ssmClient.TerminateSession(ctx)  [SSM API call]
```

**Mux port-forwarding path (no version check):**

```
OS → SIGINT/SIGQUIT/SIGTSTP
  → signal.Notify channel
  → SendFlag(TerminateSession)
  → Stop()
  → return nil
```

### Integration Points

- `version.DoesAgentSupportTerminateSessionFlag` — reads the connected agent version string.
- `datachannel.SendFlag` — sends a flag message over the WebSocket data channel.
- `session.TerminateSession` — calls SSM API for legacy shutdown.
- `errgroup` — owns the goroutine; context cancellation exits the handler.

---

## Implementation Details

### Phase 1: Core Functionality (COMPLETED)

Signal constants defined in `controlsignals.go`. Each concrete session type implements `HandleControlSignals(ctx context.Context) error` as required by the `ISessionSubTypeSupport` interface. The method is launched in an `errgroup` goroutine alongside the I/O read loop.

### Phase 2: Version-Gated Shutdown (COMPLETED)

`BasicPortForwarding.HandleControlSignals` checks `DoesAgentSupportTerminateSessionFlag` at signal receipt time. Modern agents receive a `TerminateSession` flag over the data channel; legacy agents receive an SSM API call. The mux path always uses the flag because mux availability already implies the agent version exceeds the threshold.

### Phase 3: Potential Improvements (NOT STARTED)

See Future Enhancements below.

---

## Key Technical Decisions

### Decision 1: Per-type `HandleControlSignals` rather than shared dispatcher

**Context:** Shell sessions forward signals as bytes; port sessions use them for teardown. The behaviour is fundamentally different per session type.
**Implementation:** Each concrete type implements the interface method independently.
**Trade-offs:** No shared signal channel registration; each active session creates its own `signal.Notify` registration. Simpler branching but multiplies the resource leak described below.

### Decision 2: Version gate at signal-receipt time, not at session open

**Context:** `agentVersion` is available on the struct after handshake.
**Implementation:** `DoesAgentSupportTerminateSessionFlag` called inside the signal handler loop.
**Trade-offs:** Repeated version parse on every signal (minor cost). Avoids storing a pre-computed bool on the struct.

### Decision 3: `MuxPortForwarding` skips version check

**Context:** Mux sessions require agent `> 3.0.196.0`, which already satisfies `> 2.3.722.0`.
**Implementation:** Hard-codes the flag path.
**Trade-offs:** Correct in practice but the reasoning is implicit and undocumented in code.

---

## Current State

### What's Working

- Shell sessions correctly proxy all three signals to the remote PTY as control bytes.
- Modern agents receive a clean `TerminateSession` flag on interrupt.
- Legacy agents fall back to the SSM API call.
- Context cancellation exits all handlers cleanly.

### Known Issues

1. **Signal channel leak** — none of the three active `HandleControlSignals` implementations call `signal.Stop(signals)` before returning. The registered channel persists in the Go runtime signal table, accumulating across sessions. Fix: add `defer signal.Stop(signals)` immediately after `signal.Notify` in `shellsession.go:151`, `basicportforwarding.go:156`, `muxportforwarding.go:207`.

2. **`BasicPortForwarding.HandleControlSignals` does not return after handling** — after `SendFlag`+`Stop()` the `for` loop continues (`basicportforwarding.go:170–184`). A second signal re-enters the termination branch against an already-closed stream. `MuxPortForwarding` correctly returns `nil` at line 227; `BasicPortForwarding` should match.

3. **SIGTSTP terminates port-forwarding sessions** — once `signal.Notify` claims SIGTSTP, the default job-control suspend is suppressed. Any Ctrl+Z during a port-forwarding session terminates the session instead of backgrounding the process. Either exclude SIGTSTP from port-session registration or document the behaviour explicitly.

4. **Version-parse error silently falls to API path** — `basicportforwarding.go:166–168`: if `DoesAgentSupportTerminateSessionFlag` returns an error, the code logs and continues with `terminateSessionSupported = false`, routing to the SSM API path without surfacing the error to the caller.

5. **`SignalsByteMap` unused by port sessions** — the map in `controlsignals.go:15–19` is only consumed by the shell session. Port sessions receive a signal but discard which one it was, making it impossible to differentiate SIGTSTP from SIGINT/SIGQUIT without changing handler signatures.

### Technical Debt

- No tests for `BasicPortForwarding.HandleControlSignals` (either version path).
- No tests for `MuxPortForwarding.HandleControlSignals`.
- Existing shell session test (`shellsession_test.go:69`) registers a competing `signal.Notify` alongside the handler under test; the assertion confirms OS delivery, not handler behaviour.
- Asymmetric version-gate logic between `BasicPortForwarding` and `MuxPortForwarding` is undocumented in code.

---

## Future Enhancements

### High Priority

- [ ] Add `defer signal.Stop(signals)` to all three active `HandleControlSignals` implementations to fix signal channel leak.
- [ ] Return `nil` from `BasicPortForwarding.HandleControlSignals` after handling the first signal (match `MuxPortForwarding` behaviour).
- [ ] Decide and document SIGTSTP behaviour for port sessions — exclude from registration for job-control or add comment explaining intentional termination.

### Medium Priority

- [ ] Add table-driven tests for `BasicPortForwarding.HandleControlSignals`: new-agent flag path, old-agent API path, version-parse-error path, context cancellation.
- [ ] Add tests for `MuxPortForwarding.HandleControlSignals`: signal receipt → flag+stop, context cancellation.
- [ ] Propagate version-parse error upward in `BasicPortForwarding.HandleControlSignals` instead of silently falling back.

### Low Priority

- [ ] Pre-compute `DoesAgentSupportTerminateSessionFlag` result at session open and store on struct to avoid repeated version parse (minor optimisation, improves clarity).
- [ ] Add comment in `MuxPortForwarding.HandleControlSignals` explaining why the version check is omitted.

---

## Testing

### Current Coverage

| Path | Test |
|---|---|
| `ShellSession.HandleControlSignals` — SIGINT → byte sent | `shellsession_test.go:69` (structural issues noted above) |
| `DoesAgentSupportTerminateSessionFlag` | `versionvalidator_test.go:52–180` (thorough, including exact-boundary case) |
| `BasicPortForwarding.HandleControlSignals` | None |
| `MuxPortForwarding.HandleControlSignals` | None |
| `StandardStreamForwarding.HandleControlSignals` | None (trivial no-op) |

### Testing Gaps

All port-forwarding signal paths are untested at the integration level. The shell session test has a structural weakness (competing `signal.Notify`). Context-cancellation exit paths are not tested for any implementation.

---

## Dependencies

### External Dependencies

- `os/signal` — standard library signal routing.
- `syscall` — `SIGINT`, `SIGQUIT`, `SIGTSTP` constants.

### Internal Dependencies

- `session/sessionutil` — `ControlSignals`, `SignalsByteMap`.
- `version` — `DoesAgentSupportTerminateSessionFlag`.
- `config` — `TerminateSessionFlagSupportedAfterThisAgentVersion`.
- `datachannel` — `SendFlag`, `SendInputDataMessage`.
- `session` — `TerminateSession` (SSM API wrapper).

---

## Notes

**Discovered Information:**

- The `StandardStreamForwarding` stub means non-interactive sessions silently ignore all OS signals.
- The Go runtime's `signal` package fan-outs to all registered channels; the existing test registers a competing channel, which passes trivially.
- Mux sessions are gated at `> 3.0.196.0`; the `TerminateSession` flag threshold is `> 2.3.722.0`; therefore all mux sessions already qualify for the flag path — the omitted check in `MuxPortForwarding` is safe.

**Retrospective Assessment:**

- The version-gated shutdown design is sound and well-tested at the version-comparison level.
- The signal channel leak affects every session lifecycle and should be fixed first.
- The `BasicPortForwarding` loop-continue bug after handling is the second most impactful fix.

---

*This retrospective plan was created by analyzing existing code. Use `/start-feature os-signal-session-control` to begin making improvements.*
