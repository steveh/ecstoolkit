# Unix Socket IPC - Implementation Plan (Retrospective)

**Status:** Implemented (Documented Retrospectively)
**Originally Implemented:** Unknown
**Documented:** 2026-05-31
**Last Updated:** 2026-05-31

---

## Executive Summary

Unix Socket IPC is the local IPC plumbing that underpins `MuxPortForwarding`. It serves two distinct roles:

1. **Internal in-process pipe** — a Unix domain socket at `/tmp/<FNV32a(sessionID)>_session_manager_plugin_mux.sock` is created, accepted on one end, and dialled on the other, producing a pair of connected `net.Conn` objects that become the server/client endpoints of the smux session. This is effectively using the kernel socket machinery to create an in-process pipe.
2. **External client-facing listener** — a second listener (TCP `localhost:<port>` or Unix `portParameters.LocalUnixSocket`) accepts real client connections and tunnels each over a new smux stream.

The feature spans `session/sessionutil/listener.go` (thin wrapper around `net.Listen`) and `session/portsession/muxportforwarding.go` (all logic: path generation, lifecycle, accept loops, data transfer).

**Note:** This is a retrospective implementation plan created by analysing the existing codebase.

---

## Goals

### Primary Goals
- Provide a local Unix socket endpoint for the smux client/server pair to communicate through within the same process.
- Accept external local connections (TCP or Unix) and multiplex them over the single AWS SSM data channel.

### Success Criteria
- [x] FNV32a hash socket path generated from session ID
- [x] Internal Unix socket created, accepted, and dialled in `initialize`
- [x] smux session established over the in-process socket pair
- [x] External client-facing listener accepts connections and opens smux streams
- [x] `Stop` / `cleanUp` removes the socket file on normal shutdown
- [ ] Pre-bind removal of stale socket files (crash recovery)
- [ ] Replace internal IPC socket with `net.Pipe()` (no filesystem side-effect)
- [ ] Responsive context cancellation in data-transfer loops
- [ ] Tests for `getUnixSocketPath`, `initialize`, and `cleanUp`

---

## Current Architecture

### Key Components

| File | Role |
|---|---|
| `session/sessionutil/listener.go` | `NewListener(address string) (net.Listener, error)` — thin wrapper over `net.Listen("unix", address)` |
| `session/portsession/muxportforwarding.go` | All IPC logic: path generation, `initialize`, `cleanUp`, `handleClientConnections`, `serve`, `transferDataToServer`, `handleDataTransfer` |
| `session/portsession/portsession.go` | Selects `MuxPortForwarding` via `DoesAgentSupportTCPMultiplexing`; drives `InitializeStreams` / `ReadStream` |
| `version/versionvalidator.go` | `DoesAgentSupportTCPMultiplexing` gates the entire feature |

### Data Flow

```
InitializeStreams
  └─ getUnixSocketPath → /tmp/<FNV32a(sessionID)>_..._mux.sock
  └─ initialize
       ├─ goroutine A: NewListener → Accept() → p.mgsConn (server-side net.Conn)
       └─ goroutine B: net.Dial  → smux.Client → p.muxClient

ReadStream
  ├─ transferDataToServer     ← reads p.mgsConn.conn, sends bytes to AWS datachannel
  └─ handleClientConnections  ← second listener (TCP or Unix socket per portParameters)
       └─ serve → accept loop
            └─ acceptConnection → smuxSession.OpenStream() → handleDataTransfer
```

### Integration Points
- `PortSession.SetSessionHandlers` drives `InitializeStreams` / `ReadStream`.
- `DataChannel` delivers `StreamDataMessage` payloads; `MuxPortForwarding.WriteStream` writes them to `p.mgsConn.conn`, making them readable by the smux session.
- `version.DoesAgentSupportTCPMultiplexing` and `DoesAgentSupportDisableSmuxKeepAlive` gate the feature and the smux keepalive config respectively.

---

## Implementation Details

### Phase 1: Core Functionality (COMPLETED)

- `getUnixSocketPath` generates `/tmp/<FNV32a(sessionID)>_session_manager_plugin_mux.sock`.
- `initialize` runs two concurrent goroutines (via `errgroup`) to bind/accept and dial the socket, producing `p.mgsConn` and `p.muxClient`.
- `transferDataToServer` reads `p.mgsConn.conn` in a loop and sends bytes to the AWS data channel.
- `handleClientConnections` binds a second listener and, in `serve`, accepts connections and routes each through a new smux stream via `handleDataTransfer`.

### Phase 2: Enhancements (COMPLETED)

- smux keepalive can be disabled at runtime based on agent version (`DoesAgentSupportDisableSmuxKeepAlive`), preventing the smux heartbeat from resetting the SSM idle timeout.
- External listener supports both TCP and Unix socket modes via `portParameters.LocalConnectionType`.
- `cleanUp` removes the socket file on normal shutdown (`Stop`).
- Recovery defer in `InitializeStreams` calls `cleanUp` on panic.

### Phase 3: Potential Improvements (NOT STARTED)

See Future Enhancements below.

---

## Key Technical Decisions

### Decision 1: FNV32a hash for socket path
**Context:** Session ID may contain characters invalid in a file path; a fixed-length numeric prefix avoids quoting issues.
**Implementation:** `fnv.New32a()` over the session ID bytes; decimal string prefix + `_session_manager_plugin_mux.sock` suffix in `os.TempDir()`.
**Trade-offs:** Fast and simple, but FNV32a has no collision resistance — birthday probability of collision reaches 50% around 77,000 sessions. In practice sessions are sequential so a previous socket is cleaned up before the next is created, unless the process crashed.

### Decision 2: Unix socket for in-process pipe
**Context:** smux requires a `net.Conn`; the simplest way to get two connected ends was a Unix socket.
**Implementation:** `NewListener` + `Accept` on one goroutine, `net.Dial` on another.
**Trade-offs:** Creates a filesystem artifact that must be cleaned up. `net.Pipe()` would achieve the same in-memory with no side effects.

### Decision 3: Separate internal and external listeners
**Context:** The smux server needs a `net.Conn` to serve streams on; client connections are a separate accept loop.
**Implementation:** `p.mgsConn` holds the internal pair; `handleClientConnections` manages the external listener independently.
**Trade-offs:** Correct separation of concerns, but adds complexity (two listener lifecycles, two shutdown paths).

---

## Current State

### What's Working
- FNV32a socket path generation and internal IPC socket creation.
- smux session establishment over the in-process socket pair.
- External client connection accept loop and per-connection smux stream opening.
- Socket file cleanup on normal shutdown.
- smux keepalive version gate.

### Known Issues
1. **Stale socket on crash** (`muxportforwarding.go:241–244`): No pre-bind `os.Remove` means a `kill -9` leaves the socket and the next run fails with `bind: address already in use`.
2. **`IsStreamNotSet` nil panic** (`muxportforwarding.go:106`): `p.muxClient` is `nil` until `initialize` completes; accessing `p.muxClient.conn` before that panics.
3. **`serve` returns `net.ErrClosed` as a real error** (`muxportforwarding.go:413`): Normal context-driven shutdown surfaces a spurious error that propagates up to `PortSession.SetSessionHandlers`.
4. **External Unix socket (`LocalUnixSocket`) not cleaned up** (`muxportforwarding.go:330–338`): `os.Remove` is never called for the client-facing Unix socket on exit.
5. **smux keepalive version parse error is swallowed** (`muxportforwarding.go:268–279`): If version parsing fails, an error is logged and keepalive stays enabled silently.

### Technical Debt
- 1 ms busy-sleep in `transferDataToServer` (`muxportforwarding.go:324`) — holdover from a non-blocking implementation; caps throughput to ~1,000 reads/second.
- `handleDataTransfer` ignores context for `io.Copy` (`muxportforwarding.go:451–491`) — cancellation depends on connection close rather than context propagation.
- No tests for `getUnixSocketPath`, `initialize`, `cleanUp`, or `handleClientConnections`.
- Internal IPC socket uses the filesystem where `net.Pipe()` would suffice.

---

## Future Enhancements

### High Priority
- [ ] Pre-bind `os.Remove(socketFile)` in `initialize` to recover from crashed prior process.
- [ ] Guard `IsStreamNotSet` against nil `p.muxClient` to prevent panic on early datachannel messages.
- [ ] Filter `net.ErrClosed` in `serve` to suppress spurious shutdown errors.
- [ ] Call `os.Remove` on `portParameters.LocalUnixSocket` when the external Unix listener is closed.

### Medium Priority
- [ ] Replace internal Unix IPC socket with `net.Pipe()` to eliminate filesystem side-effects and the `cleanUp` requirement.
- [ ] Remove the 1 ms sleep in `transferDataToServer`; use `conn.SetDeadline` on context cancellation for responsive shutdown.
- [ ] Propagate context into `io.Copy` via `io.Copy` with deadline or a context-aware copy helper.
- [ ] Add tests: `getUnixSocketPath` (table-driven, edge-case session IDs), `initialize` (net.Pipe mock), `cleanUp` (stale socket recovery).

### Low Priority
- [ ] Add a semaphore to bound concurrent goroutines in `serve`.
- [ ] Include the socket path in `NewListener` error messages.
- [ ] Document `PortParameters.LocalConnectionType` / `LocalUnixSocket` and validate the path before binding.

---

## Testing

### Current Coverage
- `muxportforwarding_test.go` covers `ReadStream`, `WriteStream`, and `handleDataTransfer` using `net.Pipe` mocks.
- `portsession_test.go` asserts that `MuxPortForwarding` is selected by `PortSession`.

### Testing Gaps
- `getUnixSocketPath`: pure function, zero tests.
- `initialize`: no test for the goroutine pair, race between Accept and Dial, or failure paths.
- `cleanUp`: no test for stale-socket removal or double-cleanup safety.
- `handleClientConnections` / `serve`: no test for the external accept loop or shutdown signal propagation.

---

## Documentation

### Current Documentation
- Inline comments in `muxportforwarding.go` name the smux concepts but do not explain the two-listener architecture.

### Documentation Needs
- Explain why a Unix socket is used for the internal pipe (and note the `net.Pipe()` alternative).
- Document the smux keepalive version gate intent (prevents SSM idle timeout reset).

---

## Dependencies

### External Dependencies
- `github.com/xtaci/smux` — smux multiplexing session.
- `hash/fnv` (stdlib) — FNV32a hash for socket path generation.
- `net` (stdlib) — Unix socket listener and dialler.

### Internal Dependencies
- `session/sessionutil` — `NewListener`, `ControlSignals`.
- `version` — `DoesAgentSupportTCPMultiplexing`, `DoesAgentSupportDisableSmuxKeepAlive`.
- `datachannel` — delivers `StreamDataMessage` payloads consumed by `WriteStream`.
- `config` — `TCPMultiplexingSupportedAfterThisAgentVersion`, `StreamDataPayloadSize`.

---

## Notes

**Discovered Information:**
- The internal IPC socket is used solely to get two connected `net.Conn` ends within one process; `net.Pipe()` is the correct replacement.
- The external Unix socket listener (`LocalUnixSocket`) is a separate concept for client-facing connections and has its own cleanup gap.
- `IsStreamNotSet` can panic before `initialize` completes — a race that exists in production code.

**Retrospective Assessment:**
- The two-listener architecture is conceptually clean but the implementation conflates the filesystem socket lifecycle with the smux session lifecycle, leading to cleanup bugs.
- The 1 ms sleep anti-pattern and lack of context propagation through `io.Copy` are the highest-impact performance issues.

---

*This retrospective plan was created by analysing existing code. Use `/start-feature unix-socket-ipc` to begin making improvements.*
