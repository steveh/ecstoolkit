# TCP Multiplexing (SMUX) - Context & Decisions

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

- `session/portsession/muxportforwarding.go` — all SMUX logic
- `session/portsession/portsession.go:62–74` — runtime variant selection
- `config/config.go:61–64` — version threshold constants
- `version/versionvalidator.go` — `DoesAgentSupportTCPMultiplexing`, `DoesAgentSupportDisableSmuxKeepAlive`
- `session/sessionutil/listener.go` — Unix domain socket listener wrapper
- `session/portsession/muxportforwarding_test.go` — unit tests (bypass `initialize`)

---

## Important Decisions

**Self-dial over Unix socket**: Two goroutines in an errgroup race to `Listen` and `Dial` the same FNV-hashed socket path. The resulting pair of `net.Conn` endpoints are the two sides smux wraps. Using a real socket (not `net.Pipe`) keeps smux behaviour identical to a real network.

**Two independent version thresholds**: `3.0.196.0` gates mux activation; `3.1.1511.0` gates keepalive-disable. These are separate constants because the agent shipped these capabilities in different releases.

---

## Gotchas & Learnings

- **Stale socket file risk**: if the process is killed, `<tmpdir>/<hash>_session_manager_plugin_mux.sock` is not removed. A new session whose session ID FNV-hashes to the same value will fail at `NewListener`. The fix is to `os.Remove` the path before listening.
- **`IsStreamNotSet` nil-pointer**: `p.muxClient` is nil before `InitializeStreams` completes. Any early call will panic. Guard with `if p.muxClient == nil { return true }`.
- **`initialize` is never called in tests**: all tests inject pre-built `net.Pipe` connections. The self-dial, FNV path, and keepalive flag are not covered by any test.
- **1 ms sleep in `transferDataToServer`**: shared antipattern with the other two portsession variants; hard-caps throughput at ~1 MB/s.

---

*This context file was created retrospectively by analysing existing code.*
