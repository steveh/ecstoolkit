# Session Flag Protocol - Implementation Plan (Retrospective)

**Status:** Implemented (Documented Retrospectively)
**Originally Implemented:** Unknown
**Documented:** 2026-05-31
**Last Updated:** 2026-05-31

---

## Executive Summary

The session flag protocol is an out-of-band signalling layer embedded in the normal data channel message stream. Flag messages use `PayloadType = 10` with a 4-byte big-endian `uint32` payload carrying a `PayloadTypeFlag` constant. Three flags coordinate port-forwarding lifecycle: `DisconnectToPort` (client → agent, signals TCP disconnect for reconnect-without-retunnel), `TerminateSession` (client → agent, requests session teardown on OS signal), and `ConnectToPortError` (agent → client, reports remote port unreachable).

**Note:** This is a retrospective implementation plan created by analyzing the existing codebase.

---

## Goals

### Primary Goals

- Carry lightweight lifecycle control signals over the same data channel connection as data, avoiding a separate control channel.
- Allow `BasicPortForwarding` to reuse a single data channel across multiple local TCP connections (`DisconnectToPort` → reconnect).
- Allow the client to request session teardown without a synchronous SSM API call (`TerminateSession` flag, agent ≥ `2.3.722.0`).
- Surface agent-side connection failure to the mux client (`ConnectToPortError`).

### Success Criteria

- [x] `SendFlag` encodes and sends a flag over the data channel
- [x] `BasicPortForwarding` sends `DisconnectToPort` on local TCP read error and reconnects
- [x] `BasicPortForwarding` sends `TerminateSession` on OS signal (version-gated)
- [x] `MuxPortForwarding` decodes `ConnectToPortError` and surfaces it as an error
- [x] `MuxPortForwarding` sends `TerminateSession` on OS signal (unconditional)
- [ ] `BasicPortForwarding.WriteStream` filters out inbound flag payloads (currently writes raw bytes to TCP)
- [ ] `StandardStreamForwarding.WriteStream` filters out inbound flag payloads
- [ ] Inbound flags other than `ConnectToPortError` logged rather than silently dropped

---

## Current Architecture

### Key Components

| File | Role |
|---|---|
| `message/types.go:77–94` | `PayloadType = 10` (`Flag`) constant and `PayloadTypeFlag` enum (`DisconnectToPort=1`, `TerminateSession=2`, `ConnectToPortError=3`) |
| `datachannel/datachannel.go:188–196` | `DataChannel.SendFlag` — encodes flag as big-endian uint32, calls `SendInputDataMessage(Flag, ...)` |
| `datachannel/datachannel.go:462–471` | Inbound dispatch — `Flag` has no dedicated case; falls through to `handleDefaultOutputMessage` → registered handlers |
| `session/session.go:84–91` | `Session.SendFlag` — thin pass-through to `DataChannel.SendFlag` |
| `session/portsession/portsession.go:80–83,156–169` | Registers `ProcessStreamMessagePayload` as the inbound handler; calls `portSessionType.WriteStream` |
| `session/portsession/basicportforwarding.go:107–138` | `ReadStream` — sends `DisconnectToPort` on TCP read error, reconnects |
| `session/portsession/basicportforwarding.go:142–151` | `WriteStream` — writes payload directly to TCP; does not inspect `PayloadType` (bug) |
| `session/portsession/basicportforwarding.go:154–187` | `HandleControlSignals` — sends `TerminateSession` (version-gated) or calls SSM API |
| `session/portsession/muxportforwarding.go:178–202` | `WriteStream` — switches on `PayloadType`; handles `Flag` → decodes `ConnectToPortError` |
| `session/portsession/muxportforwarding.go:205–229` | `HandleControlSignals` — sends `TerminateSession` unconditionally |
| `session/portsession/standardstreamforwarding.go:101–108` | `WriteStream` — writes raw payload; blind to `PayloadType` (same bug as basic) |
| `version/versionvalidator.go:20–23` | `DoesAgentSupportTerminateSessionFlag` — gates `TerminateSession` flag at `> 2.3.722.0` |
| `config/config.go:57–58` | `TerminateSessionFlagSupportedAfterThisAgentVersion = "2.3.722.0"` |

### Data Flow

**Outbound (client → agent):**

```
ReadStream detects TCP EOF/error
  → session.SendFlag(DisconnectToPort)
    → datachannel.SendFlag(1)
      → binary.Write(buf, BigEndian, uint32(1))
      → SendInputDataMessage(PayloadType=10, [0,0,0,1])
        → ClientMessage serialized → WebSocket send

OS signal received
  → HandleControlSignals
    → [BasicPortForwarding: version check]
    → session.SendFlag(TerminateSession)
      → ClientMessage{PayloadType:10, Payload:[0,0,0,2]} → WebSocket send
```

**Inbound (agent → client):**

```
WebSocket frame received
  → deserialize → ClientMessage
  → handleOutputMessage
    → switch PayloadType:
        5,7,8 → dedicated handshake handlers
        default (Flag=10) → handleDefaultOutputMessage
          → processOutputMessageWithHandlers
            → PortSession.ProcessStreamMessagePayload
              → portSessionType.WriteStream(outputMessage)
                → MuxPortForwarding: decode flag, handle ConnectToPortError
                → BasicPortForwarding: write raw bytes (bug — no PayloadType check)
```

### Integration Points

| System | Detail |
|---|---|
| **data-channel-streaming** | `SendFlag` uses `SendInputDataMessage` — flags share sequence-number space, resend buffer, and ACK machinery |
| **session-lifecycle** | `TerminateSession` flag triggers agent-side teardown; agent responds with `channel_closed` → `stopHandler` → `PortSession.Stop` |
| **agent-handshake-protocol** | Flags only sent after handshake completes; `ReadStream`/`HandleControlSignals` start after `OpenDataChannel` finishes handshake |
| **agent-version-feature-gating** | `BasicPortForwarding` gates `TerminateSession` flag at `> 2.3.722.0`; mux is gated at `> 3.0.196.0` so always qualifies |
| **tcp-multiplexing-smux** | `ConnectToPortError` propagates out of `WriteStream` → `ProcessStreamMessagePayload` → errgroup → session teardown |

---

## Implementation Details

### Phase 1: Core Functionality (COMPLETED)

- `PayloadTypeFlag` enum and `PayloadType = 10` constant in `message/types.go`
- `DataChannel.SendFlag` — encoding and sending
- `BasicPortForwarding`: `DisconnectToPort` on TCP disconnect; `TerminateSession` on signal (version-gated)
- `MuxPortForwarding`: `ConnectToPortError` decode in `WriteStream`; `TerminateSession` on signal

### Phase 2: Enhancements (COMPLETED)

- Version gate for `TerminateSession` flag at `> 2.3.722.0` in `version/versionvalidator.go`
- `MuxPortForwarding.WriteStream` explicit `PayloadType` switch (only mux has this)

### Phase 3: Potential Improvements (NOT STARTED)

See Known Issues and Future Enhancements below.

---

## Key Technical Decisions

### Decision 1: Flag as PayloadType in the data stream

**Context:** Avoids a separate control channel; reuses sequence-number and ACK machinery.
**Implementation:** `PayloadType = 10`; 4-byte big-endian uint32 payload.
**Trade-offs:** Flags are subject to retransmit buffering, which can delay teardown. `Flag` has no dedicated dispatch case — falls through to `handleDefaultOutputMessage` alongside `Output`, `StdErr`, `ExitCode`.

### Decision 2: No encryption for flag payloads

**Context:** The decrypt guard in `datachannel.go:963–966` only covers `Output`, `StdErr`, `ExitCode`.
**Implementation:** Flag payloads are passed through unencrypted.
**Trade-offs:** Appropriate for control signals (single uint32, no sensitive data), but inconsistency is undocumented.

### Decision 3: Per-variant WriteStream responsibility

**Context:** Each port-session variant owns its `WriteStream` method and decides what to do with flag payloads.
**Implementation:** Mux has an explicit switch; basic and standard-stream write raw bytes regardless of type.
**Trade-offs:** Creates inconsistency — inbound `ConnectToPortError` silently writes 4 garbage bytes to the local TCP stream in the basic variant.

---

## Current State

### What's Working

- `DisconnectToPort` sent correctly on TCP disconnect; reconnect loop functional in basic variant
- `TerminateSession` sent on OS signal from both variants; version gate operational
- `ConnectToPortError` decoded and surfaced as error by mux variant
- `SendFlag` shares ACK/retransmit machinery with data messages

### Known Issues

1. **`BasicPortForwarding.WriteStream` writes flag payloads to TCP** (`basicportforwarding.go:142–151`). Inbound `ConnectToPortError` ([0,0,0,3]) written as raw bytes to local TCP connection.
2. **`StandardStreamForwarding.WriteStream` same bug** (`standardstreamforwarding.go:101–108`). Inbound flags written to stdout as binary.
3. **Inbound `TerminateSession`/`DisconnectToPort` silently dropped in mux** (`muxportforwarding.go:188–199`). No default log case.
4. **`BasicPortForwarding.HandleControlSignals` does not return after first signal** (`basicportforwarding.go:170–184`). Second signal attempts `SendFlag` and `Stop()` on closed connection. Mux correctly returns after the first.
5. **`ReadStream` mutex held across blocking `stream.Read` and reconnect** (`basicportforwarding.go:107–138`). `p.mu.Lock()` held for entire loop body including `SendFlag` and `reconnect()`. `WriteStream` also takes `p.mu.Lock()`. Inbound writes stall for the full reconnect cycle — latent deadlock/stall.
6. **Version-parse error silently routes to legacy API path** (`basicportforwarding.go:166–168`). Parse error only logged; `terminateSessionSupported` becomes false.

### Technical Debt

- No tests for `BasicPortForwarding.WriteStream` with flag payload
- No tests for `MuxPortForwarding.WriteStream` with non-`ConnectToPortError` flags
- No tests for either variant's `HandleControlSignals` signal path
- No test coverage for `BasicPortForwarding.HandleControlSignals` multi-signal edge case
- `//nolint:exhaustive` on the `handleOutputMessage` switch suppresses missing-case warnings for `Flag` and other payload types

---

## Future Enhancements

### High Priority

- [ ] Add `PayloadType` check to `BasicPortForwarding.WriteStream` — discard or handle `Flag` payloads; mirror mux behavior
- [ ] Add `PayloadType` check to `StandardStreamForwarding.WriteStream` — same fix
- [ ] Fix `BasicPortForwarding.HandleControlSignals` loop to `return nil` after first `TerminateSession` + `Stop()`
- [ ] Fix `ReadStream` mutex scope — protect only `p.stream` access, not the entire read-loop body

### Medium Priority

- [ ] Add `default` log case to `MuxPortForwarding.WriteStream` flag switch for unrecognised flag values
- [ ] Add unit tests for `BasicPortForwarding.WriteStream` with `Flag` payload (both `ConnectToPortError` and others)
- [ ] Add unit tests for `MuxPortForwarding.WriteStream` with `TerminateSession` and `DisconnectToPort` flag payloads
- [ ] Add unit tests for both variants' `HandleControlSignals` asserting specific flag value sent

### Low Priority / Nice to Have

- [ ] Document the no-encryption guarantee for flag payloads in code comments
- [ ] Add a `default` case to the `handleOutputMessage` switch with a debug log (remove `//nolint:exhaustive`)
- [ ] Consider a symmetric `ConnectFromPortError` flag for client-side listener failures

---

## Testing

### Current Coverage

- `datachannel/streaming_test.go` — tests `ProcessStreamMessagePayload` handler registration; does not send flag payloads
- `session/portsession/basicportforwarding_test.go` — `TestSetSessionHandlers` sends SIGINT but does not assert flag path taken or flag value
- `session/portsession/muxportforwarding_test.go` — tests `WriteStream` with `Output` payload; no `Flag` payload tests
- `datachannel/mocks/IDataChannel.go:414–455` — generated mock for `SendFlag`

### Testing Gaps

- Inbound `Flag` payload handling in `BasicPortForwarding.WriteStream`
- Inbound `Flag` payload handling in `StandardStreamForwarding.WriteStream`
- `MuxPortForwarding.HandleControlSignals` — entirely untested
- `BasicPortForwarding.HandleControlSignals` multi-signal edge case
- `SendFlag` round-trip (encode → decode → correct flag value)

---

## Dependencies

### External Dependencies

None specific to this feature (uses standard library `encoding/binary`).

### Internal Dependencies

- `message/types.go` — `PayloadType`, `PayloadTypeFlag` constants
- `datachannel` — `SendFlag`, `SendInputDataMessage`, inbound message dispatch
- `version/versionvalidator.go` — `DoesAgentSupportTerminateSessionFlag`
- `config/config.go` — `TerminateSessionFlagSupportedAfterThisAgentVersion`

---

## Notes

**Discovered Information:**
- `Flag` payload type has no dedicated case in `handleOutputMessage` — falls through to `handleDefaultOutputMessage` identically to unknown payload types. This is intentional (flags are handled per-variant in `WriteStream`) but undocumented.
- Encryption is not applied to flag payloads (decrypt guard covers only `Output`, `StdErr`, `ExitCode`).
- `BasicPortForwarding` reconnect-without-retunnel is a distinct sub-feature: on TCP disconnect, `DisconnectToPort` is sent and the listener immediately accepts a new local connection on the same data channel. This is undocumented elsewhere.

**Retrospective Assessment:**
- The `ConnectToPortError` handling in mux is well-designed — explicit switch, meaningful error returned.
- The basic and standard-stream variants' blind `WriteStream` is a correctness bug that would be observable if the SSM agent sends `ConnectToPortError` to a basic port-forwarding session.
- Mutex design in `BasicPortForwarding.ReadStream` is the most significant structural issue.

---

*This retrospective plan was created by analyzing existing code. Use `/start-feature session-flag-protocol` to begin making improvements.*
