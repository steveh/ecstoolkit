# ECS Cluster Operations - Implementation Plan (Retrospective)

**Status:** Implemented (Documented Retrospectively)
**Originally Implemented:** Unknown
**Documented:** 2026-05-31
**Last Updated:** 2026-05-31

---

## Executive Summary

`cluster` is the top-level ECS management layer of ecstoolkit. The `Cluster` type wraps AWS SDK v2 calls behind a single struct that carries cluster identity and pre-built SDK clients. Callers construct one `Cluster` per ECS cluster and invoke methods to list/describe/deploy/restart/start/stop services, rewrite task definition image tags, run interactive console tasks, attach shell and port-forwarding sessions, and aggregate CloudWatch log group ARNs. Session attachment delegates to `executor.Executor` for the SSM wire-protocol layer.

**Note:** This is a retrospective implementation plan created by analysing the existing codebase. The feature has already been implemented.

---

## Goals

### Primary Goals

- Provide a single-type API surface for all ECS cluster management operations a caller needs.
- Abstract AWS SDK pagination, ARN parsing, and multi-step operation sequencing behind simple method calls.
- Wire into `executor.Executor` for interactive shell and port-forwarding sessions over SSM.

### Success Criteria

- [x] List and describe all REPLICA-scheduled services in a cluster
- [x] Deploy a service to a new task definition revision
- [x] Restart a service without changing its task definition
- [x] Stop a service (disable autoscaling + set desired count to 0)
- [x] Start a service (re-enable autoscaling flags)
- [x] Scale a service to an explicit count or registered min/max capacity
- [x] Control Application Auto Scaling suspension flags per service
- [x] Launch a one-off Fargate console task (sleep 86400) from a service's definition
- [x] Attach an interactive shell session to a running task container
- [x] Attach a port-forwarding session to a running task container
- [x] Replace image tags across all containers in a task definition, registering a new revision
- [x] Aggregate CloudWatch Logs log group ARNs for a set of services
- [x] Lazy-cache caller identity (user ID + account ID) via STS
- [ ] Unit tests for any cluster method
- [ ] Configurable Fargate/EC2 launch type for `RunConsole`
- [ ] Concurrent `DescribeServiceTaskDefinitions` fan-out
- [ ] Goroutine-safe STS identity cache
- [ ] Correct revision handling in `ReplaceTaskDefinitionTag`

---

## Current Architecture

### Key Components

| File | Role |
|---|---|
| `cluster/cluster.go` | `Cluster` struct, constructor, all public methods, private helpers, error sentinels |
| `cluster/autoscale.go` | `Autoscale` method — Application Auto Scaling suspension control |
| `cluster/scale.go` | `Scale` method and `scaleMinMax` helper — desired count control |
| `executor/executor.go` | SSM session wire protocol; used for `AttachShellSession` and `AttachPortForwardingSession` |
| `usage_test.go` | Canonical integration examples for all public entry points |

### Data Flow

```
Caller
  └── cluster.NewCluster(awsCfg, clusterName, logger)
        ├── ecs.NewFromConfig          → c.ecs
        ├── kms.NewFromConfig          → executor (not on Cluster)
        ├── ssm.NewFromConfig          → executor (not on Cluster)
        ├── sts.NewFromConfig          → c.sts
        ├── applicationautoscaling     → c.autoscaling
        └── executor.NewExecutor(...)  → c.executor

Caller.Deploy(ctx, serviceName, taskDefARN)
  └── ECS.UpdateService(ForceNewDeployment=true, TaskDefinition=ARN)

Caller.RunConsole(ctx, serviceName, containerName)
  └── DescribeService → ECS.DescribeServices
  └── getUserID       → STS.GetCallerIdentity (lazy, cached)
  └── ECS.RunTask (LaunchType=FARGATE, command=["sleep","86400"], EnableExecuteCommand=true)
  └── ECS.WaitUntilTasksRunning (max 5 min)
  └── return taskARN

Caller.AttachShellSession(ctx, taskARN, containerName, command)
  └── getContainerRuntimeID → ECS.DescribeTasks
  └── executor.ShellSession → ECS.ExecuteCommand → SSM WebSocket session

Caller.ReplaceTaskDefinitionTag(ctx, arnVal, replacer)
  └── splitTaskDefinitionARN (family only; revision is discarded)
  └── DescribeTaskDefinition(family)   ← fetches active revision, NOT the requested one
  └── splitImage on each container → replacer(repo, image, tag) → rebuild
  └── ECS.RegisterTaskDefinition → new revision ARN
```

### Integration Points

- **`executor` package** — `Cluster` holds an `executor.Executor`; `AttachShellSession` and `AttachPortForwardingSession` delegate entirely to it.
- **Application Auto Scaling** — `Autoscale` and `Scale(Min/Max)` use `applicationautoscaling.Client`.
- **STS** — `getCallerIdentity` populates `userID` and `accountID`, used by `RunConsole` (for task naming) and `AggregateLogGroupARNs` (for ARN construction).
- **CloudWatch Logs** — ARNs are constructed manually in `AggregateLogGroupARNs`; no CWL client is created.

---

## Implementation Details

### Phase 1: Core Functionality (COMPLETED)

Service lifecycle: `DescribeAllServices`, `DescribeService`, `Deploy`, `Restart`, `Start`, `Stop`, `setDesiredCount`. The `chunk` generic helper and error sentinel values are defined here. The constructor builds all five SDK clients.

### Phase 2: Enhancements (COMPLETED)

- `RunConsole` + `AttachShellSession` — interactive console task two-step pattern.
- `AttachPortForwardingSession` — port forwarding via SSM.
- `ReplaceTaskDefinitionTag` + `splitImage` + `splitTaskDefinitionARN` — image tag rewriting.
- `AggregateLogGroupARNs` — log group ARN aggregation for IAM/policy tooling.
- `Scale` + `Autoscale` — autoscaling suspension and desired-count control with min/max support.
- `DescribeServiceTaskDefinitions` — bulk service-plus-task-definition fetch.
- `GetFirstTaskARN` — convenience method for session attachment.

### Phase 3: Potential Improvements (NOT STARTED)

See Future Enhancements below.

---

## Key Technical Decisions

### Decision 1: Concrete clients on `Cluster`, no interfaces

**Context:** Simplifies the public constructor (single `aws.Config` argument); no options pattern required.
**Implementation:** Five SDK clients stored as concrete pointer types on the struct. `executor.Executor` also holds concrete clients.
**Trade-offs:** Zero testability without a real AWS environment. No mock injection point. All bugs are integration-level only.

### Decision 2: Lazy STS identity cache

**Context:** Not all operations need the caller's identity; avoid an unconditional API call in `NewCluster`.
**Implementation:** `getUserID` / `getAccountID` call `getCallerIdentity` on first use and write to `c.userID` / `c.accountID`.
**Trade-offs:** Not goroutine-safe. Concurrent callers before cache population cause a data race (benign value but undefined behaviour; flagged by `-race`).

### Decision 3: `RunConsole` hardcodes Fargate + `sleep 86400`

**Context:** The typical ecstoolkit use case is Fargate ECS tasks. The `sleep` command keeps the container alive without doing any work, so a shell can attach via `AttachShellSession`.
**Trade-offs:** Breaks for EC2-backed or capacity-provider-based services. The 24-hour TTL is arbitrary. `maxWaitTime` (5 min) is not configurable.

### Decision 4: `errgroup` concurrency in `scaleMinMax`

**Context:** Scaling multiple scalable targets to min/max should be concurrent.
**Implementation:** `golang.org/x/sync/errgroup` used in `scaleMinMax`; first error cancels remaining work.
**Trade-offs:** `DescribeServiceTaskDefinitions` and `AggregateLogGroupARNs` did not receive the same treatment and remain serial.

---

## Current State

### What's Working

- Full service lifecycle: deploy, restart, start (autoscaling re-enable), stop (autoscale disable + desired count 0).
- Scale to explicit count, registered min, or registered max.
- Autoscaling suspension flag control via `RegisterScalableTarget`.
- Console task launch (Fargate) and session attachment for both shell and port forwarding.
- Image tag replacement with caller-supplied `replacer` function; new task definition revision registered automatically.
- Log group ARN aggregation with deduplication.
- Well-structured error sentinels (`ErrServiceNotFound`, `ErrNoTasks`, `ErrInvalidImage`, etc.) compatible with `errors.Is`.

### Known Issues

1. **`ReplaceTaskDefinitionTag` ignores the revision in the supplied ARN** (cluster.go:228) — always modifies the latest active revision regardless of what revision was requested.
2. **`RunConsole` is hardcoded to Fargate** (cluster.go:162) — EC2 or capacity-provider services will receive wrong launch type.
3. **`Start` does not restore desired count** (cluster.go:429) — if the service was at 0 tasks, re-enabling autoscaling may not immediately start tasks.
4. **`DescribeAllServices` silently excludes DAEMON services** (cluster.go:110) — `SchedulingStrategy: REPLICA` filter is undocumented.
5. **`DescribeService` silently drops AWS `Failures`** (cluster.go:421).
6. **`splitImage` rejects digest-pinned images** (`repo/image@sha256:...` returns `ErrInvalidImage`).
7. **Shell command escaping in `AttachShellSession` is asymmetric** (cluster.go:315-326) — command binary not quoted; fails for paths with spaces.
8. **`scaleMinMax` silently ignores `Max` when both `Min` and `Max` are true** (scale.go:45-57) — `case isMin` fires first.
9. **`getCallerIdentity` cache is not goroutine-safe** (cluster.go:511-546) — data race under concurrent callers before first population.
10. **`AggregateLogGroupARNs` omits `:*` suffix** from log group ARNs (cluster.go:504).

### Technical Debt

- No unit tests anywhere in `cluster/`, `autoscale.go`, or `scale.go`.
- No interfaces on AWS clients — cannot mock ECS, STS, or AutoScaling calls.
- `DescribeServiceTaskDefinitions` and `AggregateLogGroupARNs` make serial API calls; `errgroup` fan-out would improve latency.
- `maxWaitTime` constant (cluster.go:43, 5 minutes) is not configurable.
- `NewCluster` accepts empty `clusterName` and `region` silently.

---

## Future Enhancements

### High Priority

- [ ] Fix revision-ignored bug in `ReplaceTaskDefinitionTag`: use the revision from the ARN, not the latest active.
- [ ] Add goroutine safety to `getCallerIdentity` cache (use `sync.Once` or `sync.Mutex`).
- [ ] Extract AWS client interfaces to enable unit testing (at minimum: `ecsClient`, `stsClient`, `autoscalingClient`).
- [ ] Validate `clusterName` and `region` in `NewCluster`.

### Medium Priority

- [ ] Support configurable launch type / capacity provider strategy in `RunConsole`.
- [ ] Make `maxWaitTime` configurable (functional option or `RunConsoleOptions` struct).
- [ ] Fix `Start` to optionally restore a specified desired count, or document the limitation.
- [ ] Make `DescribeServiceTaskDefinitions` concurrent (`errgroup` fan-out).
- [ ] Handle `Failures` slice in `DescribeService` (log or return as structured error).
- [ ] Fix `ScaleOptions` when both `Min` and `Max` are true (validate at entry or document precedence).

### Low Priority

- [ ] Support digest-pinned images in `splitImage` (detect `@sha256:` separator).
- [ ] Fix shell escaping in `AttachShellSession` (quote all command parts, not just args).
- [ ] Include `:*` suffix option in `AggregateLogGroupARNs` for IAM policy use cases.
- [ ] Document DAEMON service exclusion in `DescribeAllServices`.

---

## Testing

### Current Coverage

No unit tests exist in `cluster/`, `cluster/autoscale.go`, or `cluster/scale.go`. `usage_test.go` at the repo root provides integration examples but requires a live AWS environment.

### Testing Gaps

- Every public method on `Cluster` is untested without a live AWS environment.
- `splitImage`, `splitTaskDefinitionARN`, `chunk` are pure functions that could be unit-tested today without mocks.
- `scaleMinMax` concurrent behaviour is untested.
- Error path branches (`ErrServiceNotFound`, `ErrNoTasks`, `ErrInvalidImage`, etc.) are untested.

---

## Documentation

### Current Documentation

`usage_test.go` provides working examples of `NewCluster`, `DescribeAllServices`, `RunConsole`, `AttachShellSession`, and `AttachPortForwardingSession`. No godoc comments on exported methods.

### Documentation Needs

- Godoc comments on all exported methods documenting parameters, return values, and error sentinels.
- Document DAEMON service exclusion in `DescribeAllServices`.
- Document that `Start` does not restore desired count.
- Document the Fargate assumption in `RunConsole`.

---

## Dependencies

### External Dependencies

- `github.com/aws/aws-sdk-go-v2/service/ecs`
- `github.com/aws/aws-sdk-go-v2/service/sts`
- `github.com/aws/aws-sdk-go-v2/service/kms` (via executor)
- `github.com/aws/aws-sdk-go-v2/service/ssm` (via executor)
- `github.com/aws/aws-sdk-go-v2/service/applicationautoscaling`
- `golang.org/x/sync/errgroup` (in `scaleMinMax`)

### Internal Dependencies

- `executor` package — session attachment
- `log` package — structured logging
- `util/safe.go` — `SafeInt32` conversion used in `Scale`

---

## Notes

**Discovered Information:**
- `ReplaceTaskDefinitionTag` always operates on the latest active revision, not the revision in the supplied ARN — the revision is parsed but immediately discarded.
- `RunConsole` copies only `NetworkConfiguration` from the source service; `VolumeConfigurations`, `PlacementConstraints`, and `PlacementStrategy` are not copied, which is intentional for a one-off ephemeral task.
- `buildTargetID` in executor.go requires long-format task ARNs (`task/{cluster}/{id}`); old short-format ARNs return `ErrInvalidARN`.
- The `userID` field populated from STS is used only as a tag value in `RunConsole` (`StartedBy` field) — it does not affect routing or permissions.

**Retrospective Assessment:**
- The API surface is well-designed for the intended use case (Fargate-centric ECS management from Go code).
- Error sentinels are consistently defined and used.
- The lack of any interface extraction makes the package untestable in isolation.
- Several silent correctness bugs (revision ignore, Min/Max precedence, DAEMON exclusion) would be caught by unit tests.

---

*This retrospective plan was created by analysing existing code. Use `/start-feature ecs-cluster-operations` to begin making improvements.*
