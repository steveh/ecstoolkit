# ecstoolkit — Project Overview

**Project:** ecstoolkit
**Module:** `github.com/steveh/ecstoolkit`
**Stack:** Go 1.25, single module, library (no `main` package)
**Key dependencies:** AWS SDK v2 (ECS, SSM, KMS, STS, ApplicationAutoScaling), gorilla/websocket, smux, slog
**Last Updated:** 2026-05-31
**Version:** v1.1

## What this app does

`ecstoolkit` is a Go library for integrating AWS ECS session management into platform tooling. It is a hard fork and modernization of the AWS `session-manager-plugin` (v1.2.707.0). The library lets callers open interactive shell sessions or port-forwarding sessions to ECS containers via AWS SSM's data channel protocol, and provides higher-level helpers for managing ECS services (deploy, scale, autoscale, run one-off tasks).

## Layout

```
cluster/        ECS service management, autoscaling, scaling, task ops
communicator/   Thread-safe WebSocket channel with keepalive
config/         Protocol timing constants
datachannel/    Reliable ordered streaming layer (sequence, ACK, retransmit, encryption)
encryption/     AES-GCM encryption backed by AWS KMS
executor/       Top-level public API: ShellSession, PortForwardSession
jsonutil/       encoding/json helpers
log/            slog-backed log.T interface + mock
message/        MGS binary wire format + handshake types
retry/          Exponential backoff retryer
service/        OpenDataChannelInput wire struct
session/        SSM session lifecycle + plugin interfaces
  shellsession/ Interactive terminal plugin
  portsession/  Basic, mux, standard-stream port-forwarding plugins
  sessionutil/  Control signals, display mode, listener helpers
util/           Safe integer converters
version/        Agent version string comparison + feature gating
websocketutil/  Raw WebSocket connection helper
```

## Feature Status

| Feature | Status | Tasks | Notes |
|---|---|---|---|
| agent-handshake-protocol | Documented | 7/11 (64%) | No tests for challenge-response or handleHandshakeComplete; MockEncryptorBuilder nil-panic risk. |
| agent-version-feature-gating | Documented | 7/9 (78%) | `compare` fails on differing segment counts; missing boundary test for DisableSmuxKeepAlive. |
| data-channel-streaming | Documented | 7/7 (100%) | ForcePushBack drops oldest unacked msg on full buffer; retransmit goroutine not cancelled by Close(). |
| ecs-cluster-operations | Documented | 9/13 (69%) | No client interfaces; ReplaceTaskDefinitionTag ignores ARN revision; no unit tests. |
| ecs-executor-entrypoint | Documented | 6/6 (100%) | Display goroutine handles only first message (no loop); net.ErrClosed swallowed as clean exit. |
| kms-aes-gcm-encryption | Documented | 9/15 (60%) | Decrypt panics on ciphertext < 12 bytes; KMS failure silently continues in plaintext. |
| message-wire-format | Documented | 9/13 (69%) | SerializeClientMessage errors return make([]byte,1) not nil; HandshakeTimeToComplete unit mismatch. |
| os-signal-session-control | Documented | 4/11 (36%) | signal.Stop never called — channel leak; BasicPortForwarding.HandleControlSignals no-return bug. |
| platform-utilities | Documented | 9/14 (64%) | Retryer interface broken (int32/int mismatch); RepeatableExponentialRetryer wraps instead of clamping. |
| port-forwarding-session | Documented | 3/3 (100%) | ReadStream holds mutex over blocking reads; stale unix socket on crash causes bind failure. |
| session-display-mode | Documented | 3/3 (100%) | Display goroutine is dead code for modern agents; bare select (no for loop) stalls on second send. |
| session-flag-protocol | Documented | 3/3 (100%) | WriteStream writes flag bytes to TCP connection (correctness bug). |
| session-lifecycle | Documented | 6/11 (55%) | nil TokenValue silently becomes "" (ErrTimedOut); display goroutine has no ctx.Done() exit path. |
| session-resume-reconnect | Documented | 5/5 (100%) | channelToken data race; retry exhaustion exits silently with no structured notification. |
| shell-session-plugin | Documented | 7/11 (64%) | Stop() calls Close() before cancelling errgroup; ctxReader goroutine leak per cancelled read. |
| tcp-multiplexing-smux | Documented | 5/8 (63%) | Stale socket on crash; IsStreamNotSet panics if called before initialize. |
| terminal-raw-mode-resize | Documented | 7/14 (50%) | No SIGWINCH handler; resize failure cancels all session goroutines; SizeData sent unencrypted. |
| unix-socket-ipc | Documented | 5/12 (42%) | Stale socket on crash; IsStreamNotSet nil panic; net.ErrClosed surfaced as real error. |
| websocket-channel-layer | Documented | 8/13 (62%) | channelToken data race; SendMessage mutex not deferred — leak on panic. |
| websocket-open-handshake | Documented | 4/9 (44%) | retryCount never resets on success; socket not cleaned up if finalizeDataChannelHandshake fails. |

**Overall: 131/192 tasks complete (68%)**

## Integration Points

- **agent-version-feature-gating** gates tcp-multiplexing-smux (smux keepalive ≥ 3.0.196.0), port-forwarding-session (mux vs basic path), and os-signal-session-control (TerminateSession flag vs API termination).
- **kms-aes-gcm-encryption** is consumed by agent-handshake-protocol and data-channel-streaming; a KMS failure during handshake silently degrades to plaintext.
- **data-channel-streaming** sits above websocket-channel-layer and below all session plugins; sequence/ACK/retransmit and encryption handshake live here.
- **unix-socket-ipc** and **tcp-multiplexing-smux** share the same stale-socket-on-crash bug and IsStreamNotSet nil-panic in muxportforwarding.go.
- **session-display-mode**, **session-lifecycle**, and **session-resume-reconnect** all share the same broken display goroutine pattern (bare select, no for loop, no ctx.Done exit).
- **ecs-executor-entrypoint** is the public entry point; it wires ecs-cluster-operations + session-lifecycle + all session plugins.

## Changelog

- v1.1 (2026-05-31): **Full discovery complete** — all 20 features documented (131/192 tasks, 68%); added 9 features discovered post-bootstrap (agent-handshake-protocol, os-signal-session-control, session-display-mode, session-flag-protocol, session-resume-reconnect, tcp-multiplexing-smux, terminal-raw-mode-resize, unix-socket-ipc, websocket-open-handshake); updated feature status table with task counts; added integration points section; bootstrap discovery complete — checklist removed.
- v1.0 (2026-05-31): **Initial overview** — created master overview tracking 11 features from bootstrap discovery.
