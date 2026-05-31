# Port Forwarding Session - Implementation Plan (Retrospective)

**Status:** Implemented (Documented Retrospectively)
**Originally Implemented:** Unknown
**Documented:** 2026-05-31
**Last Updated:** 2026-05-31

---

## Executive Summary

Implements three concrete port-forwarding variants behind a single `IPortSession` interface. The correct variant is selected at construction time based on session type and agent version: `MuxPortForwarding` (smux multi-connection, agent ≥ 3.0.196.0), `BasicPortForwarding` (single TCP connection, older agents), or `StandardStreamForwarding` (stdin/stdout, non-`LocalPortForwarding` sessions). All three variants plug into the session-lifecycle errgroup via `SetSessionHandlers`.

**Note:** This is a retrospective implementation plan created by analysing the existing codebase. The feature has already been implemented.

---

## Goals

### Primary Goals

- Forward TCP traffic between a local port and a remote ECS container port over the SSM data channel.
- Support three transport modes: basic single-connection, smux-multiplexed multi-connection, and stdio stream.
- Gate mux vs basic selection on agent version via `version.DoesAgentSupportTCPMultiplexing`.

### Success Criteria

- [x] `IPortSession` interface satisfied by all three variants
- [x] Variant selection at `NewPortSession` based on session type and agent version
- [x] `BasicPortForwarding`: TCP accept loop, single connection, reconnect on disconnect
- [x] `MuxPortForwarding`: smux over unix socket, multi-stream, keepalive gating
- [x] `StandardStreamForwarding`: stdin/stdout forwarding
- [x] Tests for all three variants using `net.Pipe` injection
- [ ] Context-cancellable `ReadStream` for all three variants (see issue 4)
- [ ] `BasicPortForwarding.Stop` closes listener (see issue 1)
- [ ] `MuxPortForwarding.IsStreamNotSet` nil guard (see issue 3)

---

## Current Architecture

### Key Components

| File | Role |
|---|---|
| `session/portsession/portsession.go` | `PortSession` plugin, `IPortSession` interface, variant selection (`NewPortSession`) |
| `session/portsession/basicportforwarding.go` | Single-connection TCP forwarding; mutex-guarded stream; reconnect loop |
| `session/portsession/muxportforwarding.go` | smux multi-connection; unix socket self-dial; per-stream goroutines |
| `session/portsession/standardstreamforwarding.go` | stdin/stdout forwarding; simplest variant |
| `session/portsession/portsession_helper_test.go` | Shared test helpers, `net.Pipe`-based seams |
| `session/portsession/*_test.go` | Per-variant unit tests |
| `session/sessionutil/listener.go` | Unix socket `net.Listener` wrapper (used by mux) |
| `version/versionvalidator.go` | `DoesAgentSupportTCPMultiplexing`, `DoesAgentSupportDisableSmuxKeepAlive` |
| `config/config.go` | Version thresholds, smux config, `StreamDataPayloadSize` |
| `executor/executor.go` | `PortForwardSession` public entry point |

### Data Flow

```
executor.PortForwardSession
  └─ SSM StartSession → sessionType="Port", sessionProperties.type
       └─ NewPortSession (variant selection)
            └─ PortSession.SetSessionHandlers(ctx)
                 ├─ errgroup G1: HandleControlSignals(ctx)
                 │    └─ OS signals (SIGINT/SIGTERM) → SendFlag/Stop/TerminateSession
                 └─ errgroup G2:
                      InitializeStreams(agentVersion)      [set up local listener/stream]
                      ReadStream(ctx)                      [local network → datachannel]

datachannel incoming message handler
  └─ ProcessStreamMessagePayload
       └─ portSession.WriteStream(msg)                    [datachannel → local network]
```

### Integration Points

- `datachannel.IDataChannel`: `SendInputDataMessage` (ReadStream→server), `RegisterOutputStreamHandler` (WriteStream←server)
- `version.DoesAgentSupportTCPMultiplexing` / `DoesAgentSupportDisableSmuxKeepAlive`
- `session/sessionutil.NewListener` (mux unix socket)
- `config.SmuxConfig`, `config.StreamDataPayloadSize`
- `executor/executor.go`: constructs `PortForwardSession` with SSM parameters

---

## Implementation Details

### Phase 1: Core Functionality (COMPLETED)

**`IPortSession` interface** (`portsession.go:33`): six methods — `IsStreamNotSet`, `HandleControlSignals`, `InitializeStreams`, `ReadStream`, `WriteStream`, `Stop`. All variants implement all six.

**Variant selection** (`portsession.go:52–108`): `NewPortSession` checks `sessionProperties.Type`. If `"LocalPortForwarding"`, calls `DoesAgentSupportTCPMultiplexing(agentVersion)`; true → `NewMuxPortForwarding`, false → `NewBasicPortForwarding`. All other types → `NewStandardStreamForwarding`.

**`BasicPortForwarding`**:
- `InitializeStreams` → `startLocalConn` (under `mu`) → `startLocalListener` → `acceptConnection` (blocking).
- `ReadStream`: acquires `mu` at entry and holds it for the loop; reads from `p.stream`, calls `SendInputDataMessage`.
- `WriteStream`: acquires `mu`, writes payload bytes to `p.stream`.
- `reconnect`: closes existing stream, calls `acceptConnection(p.listener)` while holding `mu`.
- Injects `buildListener`/`acceptConnection` funcs for testability.

**`MuxPortForwarding`**:
- `InitializeStreams` → `getUnixSocketPath` (FNV-32a of sessionID) → `initialize(agentVersion)`.
- `initialize`: opens unix socket listener, launches errgroup with two goroutines — goroutine A accepts the connection (`mgsConn`), goroutine B dials the same socket and creates smux client (`muxClient`). This self-dial forms a local full-duplex unix socket pipe over which smux multiplexes streams.
- Smux keepalive gating: if `DoesAgentSupportDisableSmuxKeepAlive` → `smuxConfig.KeepAliveDisabled = true`.
- `ReadStream` launches `transferDataToServer` (mgsConn → datachannel) and `handleClientConnections` (accepts TCP/unix clients, forwards via `handleDataTransfer` using bidirectional `io.Copy` per smux stream).
- `Stop`: closes `mgsConn`, `muxClient`, calls `cleanUp` (removes unix socket file).

**`StandardStreamForwarding`**:
- `InitializeStreams`: assigns `os.Stdin` / `os.Stdout`.
- `ReadStream`: loop reading `p.inputStream`, sending to datachannel.
- `WriteStream`: writes to `p.outputStream`.
- `HandleControlSignals`: no-op.
- `Stop`: closes both streams.

### Phase 2: Enhancements (COMPLETED)

- `buildListener`/`acceptConnection` injection on `BasicPortForwarding` for deterministic unit tests.
- Unix socket path uniqueness via FNV-32a hash of sessionID in `MuxPortForwarding`.
- Per-variant test files with `net.Pipe`-based seams.

### Phase 3: Potential Improvements (NOT STARTED)

See Future Enhancements section.

---

## Key Technical Decisions

### Decision 1: Variant Selection at Construction Time

**Context:** Three very different transport modes needed; session-lifecycle plugin interface is uniform.
**Implementation:** `NewPortSession` inspects `sessionProperties.Type` and agent version, returns the correct concrete type.
**Trade-offs:** Clean abstraction. Downside: `agentVersion` is threaded through `InitializeStreams` even though only `MuxPortForwarding` uses it.

### Decision 2: smux Self-Dial Over Unix Socket

**Context:** smux needs a `net.Conn` pair; the mux path needs to interpose between the datachannel and real TCP clients.
**Implementation:** `initialize` opens a unix socket, then concurrently accepts on one goroutine while dialing from another, producing a `net.Conn` pair owned by the same process.
**Trade-offs:** Avoids in-process pipe abstraction (e.g., `net.Pipe`); standard unix socket semantics; socket path is derived from sessionID. Downside: leaves a socket file on disk if `Stop` is not reached.

### Decision 3: Mutex-Per-Stream in `BasicPortForwarding`

**Context:** `stream` is reassigned on reconnect; `ReadStream` and `WriteStream` run concurrently.
**Implementation:** `sync.Mutex` guards all `p.stream` access.
**Trade-offs:** Correct for field access. Actual bug: mutex is held for the entire `ReadStream` loop body, not just field access. See issue 2.

### Decision 4: `buildListener`/`acceptConnection` Injection

**Context:** Unit tests cannot depend on real TCP stack.
**Implementation:** Function fields on the struct, defaulted to `net.Listen`/`listener.Accept`. Tests override with `net.Pipe`-based fakes.
**Trade-offs:** Testable without OS resources. Pattern is consistent with `datachannel` and `session` test seams.

---

## Current State

### What's Working

- All three forwarding variants function in production.
- Version gating selects the correct variant based on agent version.
- smux keepalive is disabled for agents that support it (avoids idle timeouts).
- Tests cover the happy path for all three variants and version gating.

### Known Issues

1. **Listener leak in `BasicPortForwarding`**: `p.listener` is never closed in `Stop` (`basicportforwarding.go:80`). Unix socket file is also not deleted.
2. **Mutex held for entire `ReadStream` loop** (`basicportforwarding.go:108`): `WriteStream` blocks for the duration of any blocking `Read`. Live deadlock under back-pressure.
3. **Nil-pointer dereference in `MuxPortForwarding.IsStreamNotSet`** (`muxportforwarding.go:106`): `p.muxClient.conn` accessed before `initialize` has assigned `p.muxClient`.
4. **Context not honoured in `ReadStream`** (all three variants): blocking `Read` / `io.Copy` calls ignore `ctx`. The `ctxReader` from `shellsession/ctxio.go` solves this but is not reused.
5. **`handleDataTransfer` ignores context for `io.Copy`** (`muxportforwarding.go:451`): stalled connections leak goroutines indefinitely.
6. **`serve` goroutines are fire-and-forget** (`muxportforwarding.go:427`): per-connection goroutines not tracked by errgroup.
7. **Duplicate TCP/unix listener setup code** between `BasicPortForwarding` and `MuxPortForwarding`.
8. **`StandardStreamForwarding.Stop` panics before `InitializeStreams`**: both stream fields are nil.
9. **`HandleControlSignals` does not close listener in `BasicPortForwarding`**.
10. **`time.Sleep(time.Millisecond)` in read loops** (`basicportforwarding.go:137`, `muxportforwarding.go:323`, `standardstreamforwarding.go:96`): hard caps throughput at ~1 MB/s.
11. **FNV-32a socket path collision**: stale socket file from a killed session with same hash causes `NewListener` failure.
12. **`agentVersion` threaded through `InitializeStreams` unnecessarily**: only `MuxPortForwarding` uses it; the parameter is `_` in both other variants.

### Technical Debt

- `ctxReader` is package-private to `shellsession`; should be moved to `sessionutil` and reused by all three portsession variants.
- Listener setup code (TCP + unix) duplicated across `BasicPortForwarding` and `MuxPortForwarding`; candidate for `sessionutil` extraction.
- `muxportforwarding.initialize` self-dial pattern is non-obvious; deserves a comment explaining the intent.

---

## Future Enhancements

### High Priority

- [ ] Fix listener leak in `BasicPortForwarding.Stop` — close `p.listener`, delete unix socket file.
- [ ] Fix nil-pointer dereference in `MuxPortForwarding.IsStreamNotSet`.
- [ ] Fix `ReadStream` mutex scope in `BasicPortForwarding` — hold `mu` only for `p.stream` field access, not the loop body.
- [ ] Move `ctxReader` to `sessionutil` and use it in all three `ReadStream` implementations so context cancellation interrupts blocking reads.

### Medium Priority

- [ ] Remove `time.Sleep(time.Millisecond)` in read loops; replace with proper backpressure.
- [ ] Add nil guard to `StandardStreamForwarding.Stop`.
- [ ] Add stale-socket-file cleanup to `MuxPortForwarding.initialize` (remove before `NewListener`).
- [ ] Extract shared TCP/unix listener setup to `sessionutil`.
- [ ] Move `agentVersion` version check out of `InitializeStreams` into `NewPortSession` so all variants have a clean `_ string` signature or the interface is narrowed.

### Low Priority

- [ ] Add unit tests for `BasicPortForwarding.reconnect` path.
- [ ] Add unit test for `MuxPortForwarding.initialize` (self-dial + smux setup).
- [ ] Add unit test for `MuxPortForwarding.IsStreamNotSet` before and after init.
- [ ] Add unit test for `StandardStreamForwarding.Stop` before `InitializeStreams`.
- [ ] Add comment in `MuxPortForwarding.initialize` explaining the self-dial pattern.

---

## Testing

### Current Coverage

- `basicportforwarding_test.go`: `TestInitializePortSessionForPortForwarding` (basic stream setup), `TestSetSessionHandlers` (write path, SIGINT, agent version path with `TerminateSession` flag)
- `muxportforwarding_test.go`: `TestHandleDataTransfer` (bidirectional io.Copy), `TestHandleClientConnections` (serve loop)
- `standardstreamforwarding_test.go`: `TestReadStream`, `TestWriteStream`, `TestStop`
- `portsession_test.go`: variant selection tests (mux vs basic, old vs new agent)

### Testing Gaps

- `BasicPortForwarding.reconnect` — not tested
- `BasicPortForwarding` unix socket path — only TCP exercised
- `MuxPortForwarding.initialize` (self-dial + smux) — bypassed in all tests
- `MuxPortForwarding.IsStreamNotSet` before init — would panic
- `StandardStreamForwarding.Stop` before `InitializeStreams` — would panic
- Signal handling timing in `TestSetSessionHandlers` is fragile (`time.Sleep(time.Second)`)

---

## Documentation

### Current Documentation

- Inline comments in `portsession.go` describe the interface methods.
- No package-level doc comment.

### Documentation Needs

- Package-level `doc.go` or comment explaining the three variants and selection logic.
- Comment in `MuxPortForwarding.initialize` explaining the self-dial pattern.

---

## Dependencies

### External Dependencies

- `github.com/xtaci/smux` — stream multiplexer for `MuxPortForwarding`
- `golang.org/x/net/websocket` — not used directly here; indirect via datachannel

### Internal Dependencies

- `datachannel.IDataChannel` — `SendInputDataMessage`, `RegisterOutputStreamHandler`
- `version.DoesAgentSupportTCPMultiplexing`, `DoesAgentSupportDisableSmuxKeepAlive`
- `session/sessionutil.NewListener`
- `config.SmuxConfig`, `config.StreamDataPayloadSize`
- `message.ClientMessage`, `message.PayloadType*`

---

## Notes

**Discovered Information:**
- The smux self-dial pattern in `MuxPortForwarding.initialize` (process connects to its own unix socket) is the key architectural insight for understanding the mux path.
- `ctxReader` from `shellsession/ctxio.go` is a directly applicable pattern for making portsession reads context-aware; currently not reused.
- `time.Sleep(1ms)` in read loops is a known SSM Session Manager plugin-wide pattern that caps throughput.

**Retrospective Assessment:**
- The three-variant design with interface injection is clean and testable.
- The mutex misuse in `BasicPortForwarding` and the nil-dereference in `MuxPortForwarding` are the most likely sources of production issues.
- Context propagation gap is a latency issue on graceful shutdown: the process may hang waiting for a blocked read.

---

*This retrospective plan was created by analysing existing code. Use `/start-feature port-forwarding-session` to begin making improvements.*
