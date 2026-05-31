# Agent Version Feature Gating - Implementation Plan (Retrospective)

**Status:** Implemented (Documented Retrospectively)
**Originally Implemented:** Unknown
**Documented:** 2026-05-31
**Last Updated:** 2026-05-31

---

## Executive Summary

Controls which session capabilities are enabled at runtime by comparing the remote SSM agent's reported version string against hardcoded minimum version thresholds. Three capabilities are gated: TCP multiplexing (smux), smux keep-alive disablement, and the TerminateSession flag message. All gating flows through a single private comparator in the `version` package.

**Note:** This is a retrospective implementation plan created by analyzing the existing codebase. The feature has already been implemented.

---

## Goals

### Primary Goals
- Gate TCP multiplexing (smux) on agents ≥ 3.0.196.1
- Gate smux keep-alive disablement on agents ≥ 3.1.1511.1 (to honour SSM idle timeout)
- Gate TerminateSession flag on agents ≥ 2.3.722.1 (instead of full API termination)

### Success Criteria
- [x] Version string parsed into comparable segments
- [x] Strict greater-than comparison (threshold itself does not satisfy gate)
- [x] Three public gate functions, each reading threshold from `config/config.go`
- [x] Call sites fall back gracefully to the older behaviour on parse error
- [ ] Boundary test for `DoesAgentSupportDisableSmuxKeepAlive` at exactly `3.1.1511.0`
- [ ] Explicit comment in `MuxPortForwarding.HandleControlSignals` explaining why TerminateSession is unconditional

---

## Current Architecture

### Key Components

| File | Role |
|---|---|
| `config/config.go:57–64` | Three threshold version string constants |
| `version/versionutil.go` | `Number` struct, `NewVersion`, private `compare` |
| `version/versionvalidator.go` | Three public gate functions + private `isAgentVersionGreaterThanSupportedVersion` |
| `session/portsession/portsession.go:63` | Calls `DoesAgentSupportTCPMultiplexing` to select Basic vs Mux session |
| `session/portsession/basicportforwarding.go:165` | Calls `DoesAgentSupportTerminateSessionFlag` on each OS termination signal |
| `session/portsession/muxportforwarding.go:270` | Calls `DoesAgentSupportDisableSmuxKeepAlive` during smux client init |

### Data Flow

1. At session construction (`portsession.go:63`), the agent version string is read from `session.GetAgentVersion()`.
2. `DoesAgentSupportTCPMultiplexing` parses the version and the threshold constant, calls `compare`, returns `true` only if result is `1` (strictly greater).
3. Result determines which `IPortSession` implementation is instantiated — this choice is final for the session.
4. On OS signal in basic mode, `DoesAgentSupportTerminateSessionFlag` is re-evaluated (same agent version string, no state change in practice).
5. During mux setup, `DoesAgentSupportDisableSmuxKeepAlive` configures `smux.DefaultConfig().KeepAliveDisabled`.

### Integration Points

- Depends on `config/config.go` for threshold constants.
- Consumed exclusively by `session/portsession/` package.
- Agent version string originates from the SSM service handshake, stored on the session object.

---

## Implementation Details

### Phase 1: Core Functionality (COMPLETED)

`version/versionutil.go`: `Number` wraps `[]string` segments split on `"."`. `NewVersion` rejects empty strings with `ErrInvalidVersion`. `compare` returns `ErrLengthMismatch` if segment counts differ; otherwise compares segments left-to-right as integers.

`version/versionvalidator.go`: `isAgentVersionGreaterThanSupportedVersion(supportedVersionString, agentVersionString string) (bool, error)` parses both strings and delegates to `compare`. Returns `true` only on result `== 1`. Three thin public wrappers forward the relevant threshold constant.

### Phase 2: Enhancements (COMPLETED)

- `DoesAgentSupportDisableSmuxKeepAlive` gate added for smux keep-alive, enabling idle-timeout-compliant behaviour for newer agents while keeping keep-alive active for older ones.
- All call sites use a consistent safe-default error-handling pattern: log the error, fall back to the older/safer behaviour.

### Phase 3: Potential Improvements (NOT STARTED)

- Add boundary test for `DoesAgentSupportDisableSmuxKeepAlive` at `3.1.1511.0` → `false`.
- Add comment in `MuxPortForwarding.HandleControlSignals` explaining the implicit version-gate relationship.
- Consider exporting `compare` (or a `Compare(a, b string) (int, error)` helper) if external callers ever need raw comparison.
- Consider a best-effort comparison for mismatched segment counts (treat missing trailing segments as `0`) rather than returning an error.

---

## Key Technical Decisions

### Decision 1: Strict Greater-Than (threshold does not satisfy gate)
**Context:** The threshold constant names use `"SupportedAfterThisAgentVersion"` — the phrasing "after" is intentional.
**Implementation:** `compare` returns `1` only; `isAgentVersionGreaterThanSupportedVersion` returns `true` only when `result == 1`.
**Trade-offs:** Prevents the threshold version itself from being included; requires verified-safe minimum to be set one patch below the actual first-supporting release, or to accept that the threshold release itself is excluded.

### Decision 2: Thresholds as Config Constants, Not Code Constants
**Context:** Threshold strings live in `config/config.go`, not in `version/versionvalidator.go`.
**Implementation:** Gate functions import `config` and pass the constant to the private comparator.
**Trade-offs:** Centralises all tuneable values in one file; creates a one-way dependency from `version` → `config`.

### Decision 3: Silent Fallback on Parse Error at Call Sites
**Context:** Version strings come from an external service; parsing could fail.
**Implementation:** All three call sites log the error and fall back to the conservative/older behaviour.
**Trade-offs:** Never crashes; never escalates; makes version-parse bugs harder to notice in production without log monitoring.

---

## Current State

### What's Working
- All three gates function correctly based on test coverage.
- Call sites integrate cleanly with graceful fallback.
- Table-driven tests cover happy path, boundary, error, and edge cases for most gates.

### Known Issues
- `compare` refuses mismatched segment counts entirely; a three-segment agent version would fail all gates.
- Non-numeric pre-release suffixes (e.g., `3.0.196.0-rc1`) cause `strconv.Atoi` failure and silent fallback.

### Technical Debt
- Missing boundary test: `DoesAgentSupportDisableSmuxKeepAlive("3.1.1511.0")` should return `false`; no test asserts this.
- Implicit architectural invariant in `MuxPortForwarding.HandleControlSignals`: TerminateSession is sent unconditionally because mux requires agents above the TerminateSession threshold — not documented in code.

---

## Future Enhancements

### High Priority
- [ ] Add missing boundary test for `DoesAgentSupportDisableSmuxKeepAlive` at `3.1.1511.0`

### Medium Priority
- [ ] Add explanatory comment to `MuxPortForwarding.HandleControlSignals` re: implicit version guarantee
- [ ] Handle mismatched segment counts with best-effort comparison (treat missing trailing segments as `0`)

### Low Priority / Nice to Have
- [ ] Export a `Compare(a, b string) (int, error)` helper for use outside the package
- [ ] Structured logging of fallback decisions at call sites to aid debugging in production

---

## Testing

### Current Coverage
- `version/versionutil_test.go`: 6 tests — equal, greater, lesser, mismatch, parse, empty string
- `version/versionvalidator_test.go`: 10 tests — boundary checks for all three gates, edge cases (non-numeric, uneven, empty, comma separator)

### Testing Gaps
- No boundary test for `DoesAgentSupportDisableSmuxKeepAlive("3.1.1511.0")` → expected `false`
- No integration test verifying that `NewPortSession` actually selects `MuxPortForwarding` when version exceeds threshold

---

## Documentation

### Current Documentation
- None beyond code comments.

### Documentation Needs
- This retrospective plan.
- Inline comment in `muxportforwarding.go:HandleControlSignals` explaining the version-gate invariant.

---

## Dependencies

### External Dependencies
- Standard library only (`strconv`, `strings`).

### Internal Dependencies
- `config/config.go` — threshold version string constants
- `session/portsession/` — the only consumer

---

## Notes

**Discovered Information:**
- `compare` is private; external packages cannot use it directly.
- The `"SupportedAfterThisAgentVersion"` naming convention in `config` is the canonical signal that the listed version is excluded from the gate.
- `MuxPortForwarding.HandleControlSignals` unconditionally sends TerminateSession — safe because mux implies agent ≥ 3.0.196.1 > 2.3.722.1, but the invariant is implicit.

**Retrospective Assessment:**
- The design is clean, minimal, and well-tested for a small utility package.
- The main gap is the missing boundary test; everything else is low-severity.
- The pattern (config constants + thin validator wrappers + safe-default call sites) is reusable for any future capability gating.

---

*This retrospective plan was created by analyzing existing code. Use `/start-feature agent-version-feature-gating` to begin making improvements.*
