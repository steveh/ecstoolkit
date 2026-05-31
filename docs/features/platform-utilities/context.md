# Platform Utilities - Context & Decisions

**Last Updated:** 2026-05-31
**Current Phase:** Retrospective Documentation
**Status:** Documented (Existing Feature)

---

## Quick Status

**What's Done:**
- All five packages fully implemented (existing code)
- Retrospective documentation created

**What's Next:**
- Review for potential improvements (see implementation.md)

**Blockers:**
- None

---

## Key Files

| File | Role |
|---|---|
| `retry/retry.go` | `Retry` function — exponential-doubling, no context |
| `retry/retryer.go` | `Retryer` interface (broken) + `RepeatableExponentialRetryer` struct |
| `log/interface.go` | `T` interface; `LevelTrace = slog.Level(-8)` |
| `log/slogger.go` | `Slogger` — manual `slog.Record` construction for accurate caller PC |
| `log/mocklog.go` | `MockLog` — no-op, no call recording |
| `jsonutil/jsonutil.go` | Six `encoding/json` wrappers |
| `util/safe.go` | `SafeUint32`, `SafeInt32`, `SafeInt64` with `ErrOverflow` / `ErrNegativeValue` |
| `config/config.go` | 26 constants — timeouts, buffer sizes, retry params, plugin names, version gates |

---

## Important Decisions

**`log.T` as injected interface:** Every package accepts `log.T` at construction time. Test code passes `MockLog`; production code passes `Slogger`. No global logger.

**`Slogger` bypasses `slog.Logger` method dispatch:** Builds `slog.Record` manually and calls the handler directly to capture the correct caller PC for the custom `LevelTrace` level. This is the right approach but produces verbose duplication across five log methods.

**Two independent retry implementations:** `Retry` (function) and `RepeatableExponentialRetryer` (struct) are parallel with no shared code and no documented preference. The `Retryer` interface intended to unify them has a broken signature (`int32` vs `int`).

**`config` as bare constants:** All protocol parameters live in one file. No typed constants, no grouped blocks. Changing a value requires editing one place; misuse (wrong unit, wrong context) cannot be caught at compile time.

---

## Gotchas & Learnings

- **`Retryer` interface is broken and dead:** `Retryer.NextSleepTime` takes `int32`; `RepeatableExponentialRetryer.NextSleepTime` takes `int`. No variable is ever declared as `retry.Retryer` in the repo. The interface can be fixed or deleted.
- **`RepeatableExponentialRetryer` wraps to initial delay, not max:** When sleep would exceed `MaxDelayInMilli`, the attempt counter resets to 0 (retryer.go:41–44). This means the delay never actually reaches `MaxDelayInMilli` — it drops back to `InitialDelayInMilli`. The intent was likely to clamp at max.
- **`SafeInt32` has no underflow check:** Values below `math.MinInt32` pass the `> math.MaxInt32` guard and silently truncate. Call sites in `message/` and `shellsession` pass user-controlled values (payload length, terminal dimensions) — verify these are always non-negative before the conversion.
- **`LevelTrace` renders as `DEBUG-4` in standard slog handlers** unless a custom `ReplaceAttr` or handler is configured.
- **`RetryAttempt` constant appears unreferenced** in any non-config file. May be dead code.
- **`MockLog.With` returns the same receiver** — safe (no state), but a recording mock would enable log-content assertions in tests.

---

*This context file was created retrospectively by analysing existing code.*
