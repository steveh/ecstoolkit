# Terminal Raw Mode & Resize - Task Checklist

**Last Updated:** 2026-05-31
**Progress:** Complete (Existing Feature)

---

## Original Implementation (COMPLETED)

All original implementation tasks have been completed. This feature was documented retrospectively.

- [x] Raw mode capture (`term.GetState`) and deferred restore (`term.Restore`)
- [x] `term.MakeRaw` activation within `SetSessionHandlers`
- [x] `handleTerminalResize` polling loop (500 ms)
- [x] Dimension change detection against last-sent `SizeData`
- [x] `SizeData` JSON encoding and `SendInputDataMessage(message.Size, ...)` send
- [x] `terminalSizer` injection for testability
- [x] Retrospective documentation created

---

## Future Enhancements

See `implementation.md` Future Enhancements section for full detail.

### High Priority
- [ ] Add SIGWINCH handler to trigger immediate resize instead of waiting up to 500 ms
- [ ] Fix `ctxReader` goroutine leak in `ctxio.go` (shared with shell-session-plugin)

### Medium Priority
- [ ] Move `term.MakeRaw` before goroutine start to eliminate cooked-terminal window
- [ ] Replace `time.Sleep` with `time.NewTicker` for stable poll interval
- [ ] Propagate `getTerminalSize` error rather than silently substituting `300×100`
- [ ] Add tests: error fallback, zero-dimension rejection, no-change no-send, send-error teardown

### Low Priority
- [ ] Unexport or mutex-protect `SizeData` field
- [ ] Add ordering comment explaining why `MakeRaw` follows goroutine start

---

*This task file was created retrospectively. Add new tasks here when working on enhancements.*
