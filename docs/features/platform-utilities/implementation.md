# Platform Utilities - Implementation Plan (Retrospective)

**Status:** Implemented (Documented Retrospectively)
**Originally Implemented:** Unknown
**Documented:** 2026-05-31
**Last Updated:** 2026-05-31

---

## Executive Summary

Five cross-cutting support packages consumed by every other layer of ecstoolkit:

- **`retry/`** — exponential-backoff retry, in two independent implementations (`Retry` function and `RepeatableExponentialRetryer` struct).
- **`log/`** — structured logging abstraction (`T` interface), an `slog`-backed production implementation (`Slogger`), and a no-op mock (`MockLog`).
- **`jsonutil/`** — six thin wrappers around `encoding/json` used for message serialisation.
- **`util/`** — generic safe-narrowing converters (`SafeUint32`, `SafeInt32`, `SafeInt64`) with sentinel error values.
- **`config/`** — 26 package-level constants: buffer sizes, timeouts, retry parameters, plugin name discriminators, and agent-version feature-gate strings.

**Note:** This is a retrospective implementation plan created by analysing the existing codebase.

---

## Goals

### Primary Goals

- Provide reusable retry logic for WebSocket reconnect and generic call-retry scenarios.
- Provide a logging abstraction that all packages depend on, injected at construction time.
- Provide JSON encode/decode helpers with consistent error handling.
- Provide overflow-safe numeric type narrowing for wire-format field construction.
- Centralise all magic numbers and string constants in one package.

### Success Criteria

- [x] `Retry` function with exponential-doubling backoff
- [x] `RepeatableExponentialRetryer` struct with configurable ratio and max delay
- [x] `log.T` interface consumed by every package in the repo
- [x] `Slogger` production implementation with accurate caller attribution
- [x] `MockLog` no-op implementation used by all test files
- [x] `jsonutil.Marshal`, `Unmarshal`, `Remarshal`, `Indent`, `UnmarshalFile`, `MarshalIndent`
- [x] `SafeUint32`, `SafeInt32`, `SafeInt64` generic converters with `ErrOverflow`/`ErrNegativeValue`
- [x] All retry/protocol/plugin constants in `config/config.go`
- [ ] `Retryer` interface signature matches `RepeatableExponentialRetryer`
- [ ] Context/cancellation support in retry paths
- [ ] Jitter in retry backoff
- [ ] Unit tests for `util/safe.go`
- [ ] Unit tests for `retry.Retry` function
- [ ] `SafeInt32` underflow check for values below `math.MinInt32`
- [ ] `MockLog` call-recording for log-content assertions

---

## Current Architecture

### Key Components

| File | Role |
|---|---|
| `retry/retry.go` | `Retry(logger, attempts, sleep, fn)` — exponential-doubling standalone function |
| `retry/retryer.go` | `Retryer` interface + `RepeatableExponentialRetryer` struct |
| `retry/retryer_test.go` | One test for `RepeatableExponentialRetryer` (always-failing fn) |
| `log/interface.go` | `T` interface; five level constants including custom `LevelTrace = slog.Level(-8)` |
| `log/slogger.go` | `Slogger` — wraps `*slog.Logger`; builds `slog.Record` manually to capture caller PC |
| `log/mocklog.go` | `MockLog` — no-op `T` used in all test files |
| `jsonutil/jsonutil.go` | Six exported JSON helpers |
| `jsonutil/jsonutil_test.go` | Golden-file + table tests; testdata/ directory with 6 fixture files |
| `util/safe.go` | `SafeUint32`, `SafeInt32`, `SafeInt64` generic narrowing converters |
| `config/config.go` | 26 untyped/typed constants |

### Data Flow — Retry

```
datachannel/datachannel.go
  └── retry.RepeatableExponentialRetryer{
        CallableFunc:    reconnect function,
        GeometricRatio:  config.RetryBase (2),
        InitialDelayInMilli: config.DataChannelRetryInitialDelayMillis (100),
        MaxDelayInMilli:     config.DataChannelRetryMaxIntervalMillis (5000),
        MaxAttempts:         config.DataChannelNumMaxRetries (5),
      }.Call()
```

### Data Flow — Logging

```
NewCluster / NewSession / NewDataChannel / etc.
  └── receives log.T (injected)
  └── stores as c.logger / s.logger
  └── all internal calls use c.logger.Info(...) / .Debug(...) etc.

Tests:
  └── log.NewMockLog() → log.T (no-op, satisfies interface)
```

### Data Flow — JSON

```
session/portsession/portsession.go
  └── jsonutil.Marshal(portForwardingLocalPortPayload) → string → send over datachannel
  └── jsonutil.Unmarshal(string, &portForwardingLocalPortPayload)
```

### Data Flow — Safe Converters

```
message/clientmessage.go, message/writers.go
  └── util.SafeInt32(len(payload)) → wire-format int32 field
  └── util.SafeUint32(sequenceNumber)

session/shellsession/shellsession.go
  └── util.SafeInt32(terminalCols) → SizeData message

cluster/scale.go
  └── util.SafeUint32(desiredCount) → ECS desired count (but returns int32 — see issue below)
```

---

## Implementation Details

### `retry` Package

`Retry` (retry.go:10): loops `attempts` times, calls `fn()`, sleeps `sleep` on failure then doubles `sleep`. No context. No jitter. Returns last error.

`RepeatableExponentialRetryer` (retryer.go): `Call()` loops indefinitely until `MaxAttempts` failures. `NextSleepTime(attempt int)` returns `InitialDelayInMilli * GeometricRatio^attempt` ms. When sleep would exceed `MaxDelayInMilli`, the attempt counter resets to 0 (wraps back to initial delay rather than clamping at max — a subtle design flaw).

**Interface mismatch (retryer.go:12 vs :25):** `Retryer.NextSleepTime` declares `attempt int32`; `RepeatableExponentialRetryer.NextSleepTime` is implemented with `attempt int`. `RepeatableExponentialRetryer` does not satisfy the `Retryer` interface. The interface is never used as a variable type anywhere in the repo — it is dead API surface with a broken contract.

### `log` Package

`LevelTrace` is defined as `slog.Level(-8)` — below `slog.LevelDebug (-4)`. This is a non-standard level that requires a custom `slog.Handler` to render the level name correctly; the built-in `slog.TextHandler` will render it as `DEBUG-4`.

`Slogger` manually constructs `slog.Record` (slogger.go:25–35) and calls `s.logger.Handler().Handle(ctx, r)` directly on each log call. This is done to capture the correct caller PC (skipping 2 frames) even for the custom Trace level, which `slog.Logger`'s own methods do not handle. The pattern is correct but verbose and duplicated across five methods.

`MockLog.With` returns the same receiver (mocklog.go:29), which is safe since `MockLog` carries no state. Tests cannot assert log content.

### `jsonutil` Package

All six functions are thin wrappers over `encoding/json` with string↔`[]byte` conversion. `Remarshal` marshals `obj` to JSON bytes then unmarshals into `remarshalledObj` — useful for converting `map[string]any` to a typed struct without reflection gymnastics. `UnmarshalFile` reads the file with `os.ReadFile` then calls `Unmarshal`.

Golden files in `jsonutil/testdata/` contain expected output for the indented/marshalled forms. Tests use `testutil.DiffGolden` (or equivalent) to compare.

### `util` Package

All three functions share the same generic type constraint `~int|~int32|~int64|~uint|~uint32|~uint64`. Each converts via `int(value)` or `uint(value)` intermediate cast before range-checking.

`SafeInt32` (safe.go:28–37): checks `int(value) > math.MaxInt32` only. Does not check underflow (values below `math.MinInt32` silently truncate). On a 32-bit platform, the `int(value)` cast of an `int64` above `2^31-1` overflows before the comparison — a latent portability bug on non-64-bit targets.

`SafeInt64` (safe.go:39–50): uses a type switch; only rejects unsigned values that exceed `math.MaxInt64`; signed values pass through unconditionally regardless of magnitude.

### `config` Package

All constants are bare untyped constants (some `time.Duration` typed). No `const ( ... )` block grouping by category. The two retry-count constants `RetryAttempt = 5` and `DataChannelNumMaxRetries = 5` are identical in value; `RetryAttempt` appears unreferenced outside `config/` (potential dead constant).

---

## Key Technical Decisions

### Decision 1: `log.T` as a plain interface, not a concrete type

**Context:** Every package in the repo accepts `log.T` at construction time. This allows test code to pass `MockLog` and production code to pass `Slogger`.
**Trade-off:** No `WithSubsystem` convenience method; callers use `.With("subsystem", name)` with the key name repeated in every package.

### Decision 2: Slogger bypasses `slog.Logger` method dispatch

**Context:** `slog.Logger` has no built-in `Trace` level. Using `slog.Logger.Log(ctx, LevelTrace, ...)` would work but would produce the wrong caller PC (one frame too deep). Building a `slog.Record` manually and calling the handler directly gives accurate attribution.
**Trade-off:** Verbose duplication across five level methods. Tightly couples `Slogger` to the handler API.

### Decision 3: Two independent retry implementations

**Context:** `Retry` predates `RepeatableExponentialRetryer` (or vice versa). Neither wraps the other.
**Trade-off:** No canonical retry path. Callers must choose between function-style and struct-style with no documented guidance. The `Retryer` interface that was intended to unify them has a broken signature.

---

## Current State

### What's Working

- `log.T` interface and `Slogger`/`MockLog` are consistently used across the entire codebase.
- `jsonutil` functions cover all serialisation needs used by the port-forwarding and data-channel layers.
- `SafeUint32` and `SafeInt32` prevent silent integer overflow in wire-format construction and ECS API calls.
- `config` constants centralise all protocol parameters; changing a buffer size or retry count requires editing one file.

### Known Issues

1. **`Retryer` interface is broken** (`retryer.go:12` vs `retryer.go:25`): `int32` vs `int` parameter type mismatch — `RepeatableExponentialRetryer` does not satisfy `Retryer`. The interface is also never consumed as a type anywhere in the repo.
2. **`RepeatableExponentialRetryer` wraps to `InitialDelayInMilli` instead of clamping at `MaxDelayInMilli`** when max is exceeded (retryer.go:41–44).
3. **`SafeInt32` does not check underflow** — values below `math.MinInt32` truncate silently.
4. **`SafeInt32` and `SafeInt64` are not safe on 32-bit platforms** due to intermediate `int(value)` cast.
5. **`RetryAttempt` constant appears unreferenced** outside `config/` — dead code.
6. **Neither retry implementation supports context cancellation.**
7. **`LevelTrace` rendered as `DEBUG-4`** by the built-in `slog` text/JSON handlers.

### Technical Debt

- No tests for `util/safe.go` (edge cases: overflow, underflow, zero, max values per type).
- No tests for `retry.Retry` function (success path, partial failure, exhaustion).
- `MockLog` cannot assert log content — only silences output.
- `context.Background()` hardcoded in all `Slogger` methods.

---

## Future Enhancements

### High Priority

- [ ] Fix `Retryer` interface: change `NextSleepTime(attempt int32)` to `NextSleepTime(attempt int)`, or rename/delete the interface.
- [ ] Fix `RepeatableExponentialRetryer` max-delay clamping: replace reset-to-zero with `sleep = MaxDelayInMilli`.
- [ ] Add `SafeInt32` underflow check (values < `math.MinInt32` should return `ErrOverflow`).
- [ ] Add unit tests for `util/safe.go` (all three functions, all edge cases).

### Medium Priority

- [ ] Add context parameter to `Retry` and `RepeatableExponentialRetryer.Call` for cancellation.
- [ ] Add jitter to both retry implementations (full jitter or decorrelated jitter).
- [ ] Add `WithSubsystem(name string) T` to the `log.T` interface (or as a package-level helper).
- [ ] Add a recording `MockLog` that captures emitted messages for test assertions.
- [ ] Add tests for `retry.Retry` (success, partial failure, exhaustion).
- [ ] Audit and remove `RetryAttempt` constant if unreferenced.

### Low Priority

- [ ] Register a custom `slog.Level` name for `LevelTrace` so it renders as `TRACE` in text/JSON output.
- [ ] Group `config` constants by category with comments.
- [ ] Add `Indent` invalid-JSON test to `jsonutil`.
- [ ] Replace `context.Background()` in `Slogger` methods with a context parameter (requires `T` interface change).

---

## Testing

### Current Coverage

| Package | Tested | What is covered |
|---------|--------|-----------------|
| `retry/` | Partial | One test: `RepeatableExponentialRetryer` with always-failing function; verifies error is returned. No test for `Retry`, no success path, no partial-failure path, no max-delay wrap. |
| `log/` | None | No test file. Compile-time interface-satisfaction guards only (`var _ T = Slogger{}`). |
| `jsonutil/` | Good | All six functions exercised; golden files for formatted output; error paths for `UnmarshalFile` and `Unmarshal`; type-mismatch `Remarshal`. Gaps: `Indent` on invalid JSON, `UnmarshalFile` type-mismatch. |
| `util/` | None | No test file. |
| `config/` | N/A | Constants only; no logic to test. |

### Testing Gaps

- `util/safe.go` entirely untested — 3 functions, ~30 lines, pure logic.
- `retry.Retry` function entirely untested.
- `log.Slogger` — no assertion that correct level/caller/message reaches the handler.

---

## Documentation

### Current Documentation

No godoc comments on any exported symbol across all five packages.

### Documentation Needs

- Godoc on `Retry` (document doubling behaviour, no-context limitation).
- Godoc on `RepeatableExponentialRetryer` fields (especially the wrap-around behaviour of max-delay).
- Godoc on `log.T` interface (document `LevelTrace` value and that it requires a custom handler for correct rendering).
- Godoc on `SafeInt32` documenting the absence of underflow checking.
- Godoc on `config` constants grouped by category.

---

## Dependencies

### External Dependencies

- `golang.org/x/sync/errgroup` — not used in this package group; used by `cluster/scale.go`.
- `log/slog` (stdlib) — `Slogger` implementation.
- `golang.org/x/term` — not in this group.

### Internal Dependencies

- `log` package is consumed by: `cluster`, `session`, `datachannel`, `executor`, `websocketutil`, `communicator`, `encryption`, `session/portsession/*`, `session/shellsession`, `session/sessionutil`, and all their test files.
- `retry` package is consumed by: `datachannel/datachannel.go`.
- `jsonutil` package is consumed by: `session/portsession/portsession.go`, test helpers in `datachannel` and `portsession`.
- `util` package is consumed by: `message/clientmessage.go`, `message/writers.go`, `session/shellsession/shellsession.go`, `cluster/scale.go`.
- `config` package is consumed by: `datachannel`, `communicator`, `session/portsession/*`, `session/shellsession`, `version`, `cluster`.

---

## Notes

**Discovered Information:**
- `Retryer` interface is never used as a variable type anywhere in the repo. It exists only as a declared interface with no consumer. Combined with the signature mismatch, it is effectively dead code.
- `RetryAttempt = 5` in `config/config.go` appears to be a duplicate of `DataChannelNumMaxRetries = 5`. Grep shows no usage of `RetryAttempt` outside `config/` itself.
- `LevelTrace = slog.Level(-8)` is two levels below `slog.LevelDebug (-4)`. Standard `slog` handlers render unknown levels as `DEBUG-N`. A custom `slog.Handler` or `ReplaceAttr` function is required for `TRACE` to render correctly.
- `SafeInt32` is used for ECS desired-count in `cluster/scale.go` (line calls `util.SafeUint32` then passes to `DesiredCount *int32`) — the caller chain crosses unsigned/signed boundaries. Review each call site when fixing the underflow gap.

**Retrospective Assessment:**
- The `log.T` interface design is the strongest part: clean, minimal, consistently injected, easily mockable.
- The `config` constants approach works but would benefit from grouping and typed constants where appropriate.
- `retry` has the most actionable debt: broken interface, wrong max-delay behaviour, missing context support, and near-zero test coverage.
- `util/safe.go` is trivially testable and the underflow gap is a latent correctness bug.

---

*This retrospective plan was created by analysing existing code. Use `/start-feature platform-utilities` to begin making improvements.*
