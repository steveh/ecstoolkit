# Unix Socket IPC - Context & Decisions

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

- `session/sessionutil/listener.go` — `NewListener(address string) (net.Listener, error)`, thin wrapper over `net.Listen("unix", address)`
- `session/portsession/muxportforwarding.go` — all IPC logic: `getUnixSocketPath`, `initialize`, `cleanUp`, `handleClientConnections`, `serve`, `transferDataToServer`, `handleDataTransfer`
- `session/portsession/portsession.go` — selects `MuxPortForwarding` based on agent version
- `version/versionvalidator.go` — `DoesAgentSupportTCPMultiplexing` and `DoesAgentSupportDisableSmuxKeepAlive`

---

## Important Decisions

- **FNV32a hash for socket path:** session ID bytes → `uint32` decimal prefix + `_session_manager_plugin_mux.sock` in `os.TempDir()`. Avoids filesystem-unsafe characters. No collision resistance.
- **Unix socket for internal pipe:** used to obtain two connected `net.Conn` ends within one process. `net.Pipe()` would achieve this in-memory without filesystem side-effects.
- **Two distinct listeners:** internal IPC socket (`p.mgsConn`) vs external client-facing listener (`handleClientConnections`). Each has a separate lifecycle.

---

## Gotchas & Learnings

- **Stale socket on crash:** `cleanUp` is only called from `Stop` and a panic recovery defer. A `kill -9` leaves the socket; the next run fails with `bind: address already in use`. No pre-bind `os.Remove` exists.
- **`IsStreamNotSet` nil panic:** `p.muxClient` is `nil` until `initialize` completes. An early datachannel `StreamDataMessage` can trigger `IsStreamNotSet` before init, causing a nil dereference panic.
- **`net.ErrClosed` surfaces as error:** normal context-driven shutdown closes the external listener, which makes `Accept` return `net.ErrClosed`; this is not filtered in `serve` and propagates up as a real error.
- **External Unix socket not cleaned up:** `portParameters.LocalUnixSocket` is never `os.Remove`d on shutdown.
- **1 ms busy-sleep:** `transferDataToServer` unconditionally sleeps 1 ms after every read, capping throughput to ~1,000 reads/second.

---

*This context file was created retrospectively by analysing existing code.*
