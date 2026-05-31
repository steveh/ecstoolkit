# Agent Version Feature Gating - Context & Decisions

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

- `config/config.go:57–64` — three threshold version string constants
- `version/versionutil.go` — `Number`, `NewVersion`, private `compare`
- `version/versionvalidator.go` — three public gate functions + private comparator
- `version/versionutil_test.go` — comparator unit tests
- `version/versionvalidator_test.go` — gate function tests incl. boundary cases
- `session/portsession/portsession.go:63` — gate call to select Basic vs Mux session
- `session/portsession/basicportforwarding.go:165` — gate call for TerminateSession flag
- `session/portsession/muxportforwarding.go:270` — gate call for smux keep-alive config

---

## Important Decisions

- Threshold version is **excluded** from the gate (strictly greater-than). The constant names use `"SupportedAfterThisAgentVersion"` to make this explicit.
- Threshold constants live in `config/config.go`, not in the `version` package, centralising all tuneable values.
- All call sites use silent-fallback-on-error: parse failure logs the error and uses the conservative/older behaviour.
- `MuxPortForwarding.HandleControlSignals` sends TerminateSession unconditionally — safe because mux is only selected when agent ≥ 3.0.196.1, which is above the TerminateSession threshold of 2.3.722.1.

---

## Gotchas & Learnings

- `compare` returns `ErrLengthMismatch` for versions with different segment counts; a three-segment version string fails every gate silently.
- Pre-release suffixes (e.g., `-rc1`) cause `strconv.Atoi` failure and silent fallback to the older behaviour.
- The missing boundary test for `DoesAgentSupportDisableSmuxKeepAlive` at `3.1.1511.0` is the only notable test gap.

---

*This context file was created retrospectively by analyzing existing code.*
