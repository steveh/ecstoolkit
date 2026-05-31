# ecstoolkit — Project Overview

**Project:** ecstoolkit
**Module:** `github.com/steveh/ecstoolkit`
**Stack:** Go 1.25, single module, library (no `main` package)
**Key dependencies:** AWS SDK v2 (ECS, SSM, KMS, STS, ApplicationAutoScaling), gorilla/websocket, smux, slog

## What this app does

`ecstoolkit` is a Go library for integrating AWS ECS session management into platform tooling. It is a hard fork and modernization of the AWS `session-manager-plugin` (v1.2.707.0). The library lets callers open interactive shell sessions or port-forwarding sessions to ECS containers via AWS SSM's data channel protocol, and provides higher-level helpers for managing ECS services (deploy, scale, autoscale, run one-off tasks). [inferred — confirm]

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

| Feature | Status |
|---|---|
| message-wire-format | Not Documented |
| kms-aes-gcm-encryption | Not Documented |
| websocket-channel-layer | Not Documented |
| data-channel-streaming | Not Documented |
| agent-version-feature-gating | Not Documented |
| session-lifecycle | Not Documented |
| ecs-executor-entrypoint | Not Documented |
| shell-session-plugin | Not Documented |
| port-forwarding-session | Not Documented |
| ecs-cluster-operations | Not Documented |
| platform-utilities | Not Documented |

See [`docs/features/_discovery-checklist.md`](features/_discovery-checklist.md) for the full discovery order and instructions.
