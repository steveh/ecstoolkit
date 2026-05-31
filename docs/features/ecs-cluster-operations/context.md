# ECS Cluster Operations - Context & Decisions

**Last Updated:** 2026-05-31
**Current Phase:** Retrospective Documentation
**Status:** Documented (Existing Feature)

---

## Quick Status

**What's Done:**
- Feature fully implemented (existing code in `cluster/`)
- Retrospective documentation created

**What's Next:**
- Review for potential improvements (see implementation.md)

**Blockers:**
- None

---

## Key Files

| File | Role |
|---|---|
| `cluster/cluster.go` | `Cluster` struct, constructor, all public methods, error sentinels |
| `cluster/autoscale.go` | `Autoscale` — Application Auto Scaling suspension flags |
| `cluster/scale.go` | `Scale` + `scaleMinMax` — desired count control |
| `executor/executor.go` | Session wire protocol; used for shell and port-forwarding attachment |
| `usage_test.go` | Integration examples |

---

## Important Decisions

**Concrete AWS clients, no interfaces:** All five SDK clients (`ecs`, `sts`, `kms`, `ssm`, `applicationautoscaling`) are stored as concrete types. There are no client interfaces. This means the package cannot be unit-tested without a live AWS environment.

**Lazy STS identity cache:** `getCallerIdentity` is called on first use of `getUserID` or `getAccountID`. The cache is not goroutine-safe — concurrent callers before first population cause a benign data race.

**Fargate-only `RunConsole`:** `LaunchType` is hardcoded to `FARGATE`. EC2 and capacity-provider services are not supported.

**`Start` does not restore desired count:** `Start` re-enables autoscaling suspension flags only. If the service had been stopped at 0 tasks and the autoscaling minimum is also 0, the service will not start tasks.

---

## Gotchas & Learnings

- `ReplaceTaskDefinitionTag` parses the revision from the supplied ARN but immediately discards it (`_`). It always operates on the latest active revision of the family, not the revision in the ARN.
- `DescribeAllServices` silently filters to `REPLICA` scheduling strategy. DAEMON-scheduled services are never returned.
- `splitImage` returns `ErrInvalidImage` for digest-pinned images (`repo/image@sha256:...`). `ReplaceTaskDefinitionTag` will abort if any container in the task definition uses a digest pin.
- `ScaleOptions{Min: true, Max: true}` silently applies `Min` and ignores `Max` due to `switch` case ordering in `scaleMinMax`.
- `buildTargetID` in `executor` requires long-format task ARNs. Old short-format ARNs (`task/{id}`) return `ErrInvalidARN` at session attach time.
- `AggregateLogGroupARNs` returns ARNs without the `:*` wildcard suffix. Some IAM and CloudWatch API calls require the suffix.

---

*This context file was created retrospectively by analysing existing code.*
