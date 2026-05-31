# ECS Executor Entrypoint - Context & Decisions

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

- `executor/executor.go` — public API (`NewExecutor`, `NewFromConfig`, `ShellSession`, `PortForwardSession`)
- `usage_test.go` — canonical usage examples (root package, non-runnable)
- `cluster/cluster.go` — higher-level wrapper that resolves `ContainerRuntimeID` before calling executor

---

## Important Decisions

**Session type from handshake, not API response.** The executor cannot determine shell vs port until the SSM agent's `HandshakeRequest` arrives. `initSession` blocks on `OpenDataChannel` then switches on the returned session-type string.

**`ContainerRuntimeID` is caller's responsibility.** `ShellSession` requires both `ContainerName` (for `ecs.ExecuteCommand`) and `ContainerRuntimeID` (for the SSM target ID). `cluster.AttachShellSession` resolves the runtime ID via `ecs.DescribeTasks` before calling the executor. Raw executor callers must do this themselves.

**`NewExecutor` vs `NewFromConfig`.** `NewExecutor` accepts pre-built AWS clients (useful for testing or custom endpoints). `NewFromConfig` builds all three clients from a single `aws.Config`.

---

## Gotchas & Learnings

- `session.OpenDataChannel` display goroutine is a `select` (not a loop) — it handles only the first display message then exits. Subsequent display messages stall the data channel message loop.
- `net.ErrClosed` from `SetSessionHandlers` is swallowed as a clean exit (executor.go:224). Cannot distinguish intentional close from unexpected disconnect.
- `cluster.Cluster` is a convenience wrapper around `executor.Executor`, not a peer. Prefer `cluster` unless you have `ContainerRuntimeID` already.
- `buildTargetID` requires the ARN to have at least three resource path segments; short ARNs without a cluster prefix in the task ARN will error.

---

*This context file was created retrospectively by analysing existing code.*
