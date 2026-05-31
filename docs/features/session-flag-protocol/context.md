# Session Flag Protocol - Context & Decisions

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

- `message/types.go:77–94` — `PayloadType = 10` and `PayloadTypeFlag` constants
- `datachannel/datachannel.go:188–196` — `DataChannel.SendFlag` encoding
- `datachannel/datachannel.go:462–471` — inbound dispatch (Flag falls to default handler)
- `session/session.go:84–91` — `Session.SendFlag` pass-through
- `session/portsession/basicportforwarding.go:107–187` — `ReadStream` (sends `DisconnectToPort`), `WriteStream` (bug: blind to flags), `HandleControlSignals` (sends `TerminateSession`)
- `session/portsession/muxportforwarding.go:178–229` — `WriteStream` (handles `ConnectToPortError`), `HandleControlSignals`
- `session/portsession/standardstreamforwarding.go:101–108` — `WriteStream` (bug: blind to flags)
- `version/versionvalidator.go:20–23` — `DoesAgentSupportTerminateSessionFlag`
- `config/config.go:57–58` — `TerminateSessionFlagSupportedAfterThisAgentVersion`

---

## Important Decisions

**Flag as PayloadType in data stream:** Reuses sequence-number and ACK machinery; no separate control channel needed. `Flag (10)` has no dedicated dispatch case in `handleOutputMessage` — falls through to `handleDefaultOutputMessage`. Each port-session variant owns flag handling in its `WriteStream`.

**No encryption for flag payloads:** Decrypt guard covers only `Output`, `StdErr`, `ExitCode`. Flags pass through unencrypted. Appropriate for uint32 control signals but undocumented.

**Per-variant WriteStream responsibility:** Mux has explicit `PayloadType` switch; basic and standard-stream do not — creating the inbound-flag-written-to-TCP bug.

---

## Gotchas & Learnings

- `BasicPortForwarding.WriteStream` writes inbound flag payloads (including `ConnectToPortError` = `[0,0,0,3]`) directly to the local TCP connection. Observable if the SSM agent sends `ConnectToPortError` to a basic session.
- `BasicPortForwarding.ReadStream` holds `p.mu.Lock()` for the entire read-loop body including `SendFlag` and `reconnect()`. `WriteStream` also takes `p.mu.Lock()`. Inbound writes stall for the full reconnect cycle.
- `BasicPortForwarding.HandleControlSignals` does not return after the first `TerminateSession` + `Stop()` — a second signal triggers another `SendFlag` and `Stop()` on a closed connection.
- `DoesAgentSupportTerminateSessionFlag` parse errors are silently swallowed; the code falls back to the SSM API path.
- Mux is always eligible for the `TerminateSession` flag path (gated at `> 3.0.196.0`, the same gate as mux itself).

---

*This context file was created retrospectively by analyzing existing code.*
