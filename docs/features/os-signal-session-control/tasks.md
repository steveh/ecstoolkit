# OS Signal Session Control - Task Checklist

**Last Updated:** 2026-05-31
**Progress:** Complete (Existing Feature)

---

## Original Implementation (COMPLETED)

All original implementation tasks have been completed. This feature was documented retrospectively.

- [x] Core signal handling implemented for shell, basic port, mux port, and standard stream session types
- [x] Version-gated shutdown path in `BasicPortForwarding`
- [x] Context-cancellable errgroup goroutine integration
- [x] Retrospective documentation created

---

## Future Enhancements

See `implementation.md` Future Enhancements section for full detail.

### High Priority
- [ ] Add `defer signal.Stop(signals)` to all three active `HandleControlSignals` implementations
- [ ] Return `nil` from `BasicPortForwarding.HandleControlSignals` after handling first signal
- [ ] Decide and document SIGTSTP behaviour for port sessions

### Medium Priority
- [ ] Add tests for `BasicPortForwarding.HandleControlSignals` (flag path, API path, error path, ctx cancel)
- [ ] Add tests for `MuxPortForwarding.HandleControlSignals`
- [ ] Propagate version-parse error upward instead of silently falling back to API path

### Low Priority
- [ ] Pre-compute `DoesAgentSupportTerminateSessionFlag` at session open
- [ ] Add comment in `MuxPortForwarding.HandleControlSignals` explaining omitted version check

---

*This task file was created retrospectively. Add new tasks here when working on enhancements.*
