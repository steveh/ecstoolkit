# TCP Multiplexing (SMUX) - Implementation Plan (Retrospective)

**Status:** Implemented (Documented Retrospectively)
**Originally Implemented:** Unknown
**Documented:** 2026-05-31
**Last Updated:** 2026-05-31

---

## Executive Summary

`MuxPortForwarding` multiplexes multiple concurrent TCP client connections over a single SSM data channel using the [smux](https://github.com/xtaci/smux) library. It is selected at runtime when the remote SSM agent version is > `3.0.196.0`. A keepalive-disable optimisation is applied when agent version > `3.1.1511.0`.

**Note:** This is a retrospective implementation plan created by analysing the existing codebase.

---

## Goals

### Primary Goals
- Support multiple simultaneous TCP connections over a single WebSocket/SSM data channel session.
- Gate activation on agent version to ensure backward compatibility.
- Negotiate smux keepalive behaviour based on agent capability.

### Success Criteria
- [x] Multiple TCP streams multiplexed over one data channel connection
- [x] Agent-version-gated activation (`> 3.0.196.0`)
- [x] Keepalive disabled when agent supports it (`> 3.1.1511.0`)
- [x] Clean teardown of Unix socket, smux session, and listener
- [ ] `initialize` path covered by unit tests
- [ ] Per-connection goroutines tracked and waited on
- [ ] Context-aware `io.Copy` to honour cancellation
- [ ] Max concurrent stream limit enforced

---

## Current Architecture

### Key Components

| File | Role |
|---|---|
| `session/portsession/muxportforwarding.go` | All SMUX multiplexing logic |
| `session/portsession/portsession.go:62–74` | Runtime variant selection |
| `config/config.go:61–64` | Version threshold constants |
| `version/versionvalidator.go` | `DoesAgentSupportTCPMultiplexing`, `DoesAgentSupportDisableSmuxKeepAlive` |
| `version/versionutil.go` | Four-part dotted-version comparator |
| `session/sessionutil/listener.go` | `NewListener` — `net.Listen("unix", …)` wrapper |
| `session/portsession/muxportforwarding_test.go` | Unit tests (bypass `initialize`) |

### Data Flow

```
Local TCP client
      |
      v
handleClientConnections (TCP listener on PortParameters.LocalPortNumber)
      |
      v
muxClient.session.OpenStream()   <-- smux client opens new stream
      |
      v
handleDataTransfer (two io.Copy goroutines, stream <-> TCP conn)
      |                                               |
      v                                               v
smux stream bytes (via unix socket)          TCP client bytes
      |
      v
mgsConn.conn (server side of self-dial unix socket)
      |
      v
transferDataToServer  -->  DataChannel.SendInputDataMessage(Output, bytes)
                                         |
                                         v
                                  SSM data channel (WebSocket)
                                         |
                                         v
                                  Remote SSM agent
```

Inbound path (agent → client) is the reverse: `WriteStream` receives `message.Output` and writes to `mgsConn.conn`; smux demultiplexes to the correct stream; `io.Copy` delivers to the TCP client.

### Integration Points

- `session/portsession/portsession.go` — selects this variant via `DoesAgentSupportTCPMultiplexing`
- `datachannel` — data channel message sending/receiving
- `version` package — both gating functions
- `session/sessionutil` — `NewListener` (Unix socket), `ControlSignals` (SIGINT/SIGTERM)
- `config` — `StreamDataPayloadSize` (1 KB read buffer), two version threshold strings

---

## Implementation Details

### Phase 1: Core Functionality (COMPLETED)

**Self-dial unix socket setup** (`initialize`, `muxportforwarding.go:241–295`):

1. `getUnixSocketPath` FNV-32a-hashes the session ID → `<tmpdir>/<hash>_session_manager_plugin_mux.sock`.
2. Two concurrent goroutines in an `errgroup`:
   - Goroutine A: `sessionutil.NewListener` → `Accept()` → stores as `mgsConn`.
   - Goroutine B: `net.Dial("unix", socketFile)` → stores as `muxConn`.
3. `smux.Client(muxConn, smuxConfig)` wraps the dialled end → `muxClient`.

**Stream multiplexing** (`ReadStream`, `muxportforwarding.go:157–175`):

- `transferDataToServer`: 1 KB loop read from `mgsConn.conn` → `SendInputDataMessage(Output, …)`.
- `handleClientConnections`: TCP/Unix listener on local port; per-connection `OpenStream()` → `handleDataTransfer`.

**Inbound demultiplexing** (`WriteStream`, `muxportforwarding.go:178–202`):

- `message.Output` payload → write to `mgsConn.conn` → smux delivers to correct stream.
- `message.Flag / ConnectToPortError` → return `ErrConnectionFailed`.

### Phase 2: Keepalive Negotiation (COMPLETED)

`DoesAgentSupportDisableSmuxKeepAlive(agentVersion)` is called during `initialize`. If true, `smuxConfig.KeepAliveDisabled = true`. All other smux config fields remain at library defaults. The two version thresholds are independent because mux support and keepalive-disable shipped in different agent releases.

### Phase 3: Potential Improvements (NOT STARTED)

See Future Enhancements below.

---

## Key Technical Decisions

### Decision 1: Self-dial over Unix socket instead of `net.Pipe`
**Context:** smux requires a `net.Conn`; `net.Pipe` would also satisfy this.
**Implementation:** Two goroutines race to listen and dial the same FNV-hashed socket path.
**Trade-offs:** Real unix socket gives identical code paths to a real network connection. FNV-hash provides per-session uniqueness. Downside: leaves a socket file that can block a new session if the process crashes (see Known Issues).

### Decision 2: Two independent version thresholds
**Context:** mux support (`3.0.196.0`) and keepalive-disable (`3.1.1511.0`) shipped in separate agent releases.
**Implementation:** Two separate constants in `config/config.go`, two separate validator functions.
**Trade-offs:** Explicit and auditable. No implicit coupling between the two features.

### Decision 3: Fire-and-forget per-connection goroutines
**Context:** Each accepted connection spawns `go p.acceptConnection(ctx, conn)`.
**Implementation:** `serve` does not track these goroutines in a WaitGroup.
**Trade-offs:** Simple to write; leaks in-flight goroutines when `ReadStream` exits.

---

## Current State

### What's Working
- Multiple concurrent TCP streams over a single SSM data channel
- Agent-version-gated activation and keepalive negotiation
- Clean teardown via `Stop()` → `mgsConn.close()` + `muxClient.close()` + `cleanUp()`
- SIGINT/SIGTERM handled via `HandleControlSignals`

### Known Issues
1. **Stale socket file on crash** (`muxportforwarding.go:138`): `cleanUp` only runs via `Stop`. A crashed process leaves the socket; a new session whose session ID FNV-hashes to the same value will fail at `NewListener`. Fix: remove the file before calling `NewListener`.
2. **`IsStreamNotSet` nil dereference** (`muxportforwarding.go:106`): `p.muxClient` is nil until `initialize` completes. `p.muxClient.conn` panics if called before `InitializeStreams`. Fix: guard with `if p.muxClient == nil { return true }`.
3. **Per-connection goroutines not tracked** (`muxportforwarding.go:427`): `serve` spawns `go p.acceptConnection` without a WaitGroup; in-flight goroutines outlive `ReadStream` exit.
4. **Context not honoured in `io.Copy`** (`muxportforwarding.go:451`): `handleDataTransfer` passes `ctx` to an errgroup but both `io.Copy` calls are blocking and context-unaware. Stalled streams hold goroutines indefinitely.
5. **Blocking `Read` ignores cancellation** (`muxportforwarding.go:298–327`): `transferDataToServer` checks `ctx.Done()` in a `select/default` between reads only; a blocking `Read` cannot be cancelled.
6. **1 ms sleep throughput cap** (`muxportforwarding.go:324`): present after every send; caps throughput at ~1 MB/s.
7. **No max stream count**: smux defaults allow ~4 billion streams; no connection limit is enforced.
8. **`initialize` not directly tested**: all tests construct `MuxPortForwarding` with pre-built `net.Pipe`-based connections, bypassing the self-dial, `NewListener`, FNV path, and keepalive flag.

### Technical Debt
- Items 1–8 above
- `smux.DefaultConfig()` used as base with only `KeepAliveDisabled` customised; window size and stream limits use library defaults that may not be optimal for SSM session sizes.

---

## Future Enhancements

### High Priority
- [ ] Remove stale socket file before `NewListener` call to prevent post-crash bind failure
- [ ] Guard `IsStreamNotSet` against nil `muxClient`
- [ ] Track per-connection goroutines in a WaitGroup; wait on `ReadStream` exit

### Medium Priority
- [ ] Make `io.Copy` in `handleDataTransfer` context-aware (use `io.Copy` with `SetDeadline` pattern or a context-aware copy helper)
- [ ] Add direct unit test for `initialize` (self-dial, keepalive flag, FNV path)

### Low Priority / Nice to Have
- [ ] Remove 1 ms sleep; replace with proper flow control
- [ ] Enforce a configurable max concurrent stream count via smux config
- [ ] Tune smux window size for typical SSM payload sizes

---

## Testing

### Current Coverage
- `muxportforwarding_test.go`: `TestReadStream`, `TestWriteStream`, `TestHandleDataTransfer*`
- Tests construct `MuxPortForwarding` with pre-built `net.Pipe` connections; `initialize` is never called in tests.

### Testing Gaps
- `initialize`: self-dial, `NewListener`, FNV path generation, keepalive flag setting
- `Stop` / `cleanUp` removing the socket file
- Nil `muxClient` guard in `IsStreamNotSet`
- Stale-socket recovery

---

## Documentation

### Current Documentation
- `docs/features/port-forwarding-session/` — covers all three variants at a higher level
- Code comments in `muxportforwarding.go` are sparse

### Documentation Needs
- This file
- Consider a note in `docs/features/port-forwarding-session/implementation.md` cross-referencing this

---

## Dependencies

### External Dependencies
- `github.com/xtaci/smux` — multiplexing library
- Standard library: `net`, `os`, `hash/fnv`

### Internal Dependencies
- `version` package — `DoesAgentSupportTCPMultiplexing`, `DoesAgentSupportDisableSmuxKeepAlive`
- `config` — `TCPMultiplexingSupportedAfterThisAgentVersion`, `TCPMultiplexingWithSmuxKeepAliveDisabledAfterThisAgentVersion`, `StreamDataPayloadSize`
- `session/sessionutil` — `NewListener`, `ControlSignals`
- `datachannel` — `IDataChannel.SendInputDataMessage`
- `message` — payload type constants (`Output`, `Flag`, `ConnectToPortError`, `TerminateSession`)

---

## Notes

**Discovered Information:**
- The self-dial pattern using a real unix socket (not `net.Pipe`) is a deliberate choice for compatibility with smux internals.
- The two-threshold version gating is a direct consequence of agent release cadence, not an over-engineered design.
- All three `ReadStream` variants (basic, mux, standard-stream) share the same 1 ms sleep throughput antipattern.

**Retrospective Assessment:**
- The core multiplexing logic is correct and well-structured.
- The nil-pointer and stale-socket issues are real crash risks that should be addressed before any production use where processes can be killed mid-session.
- Test coverage of `initialize` is the most significant gap.

---

*This retrospective plan was created by analysing existing code. Use `/start-feature tcp-multiplexing-smux` to begin making improvements.*
