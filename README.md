# ecstoolkit

[![Go Reference](https://pkg.go.dev/badge/github.com/steveh/ecstoolkit.svg)](https://pkg.go.dev/github.com/steveh/ecstoolkit)
[![CI](https://github.com/steveh/ecstoolkit/actions/workflows/ci.yml/badge.svg)](https://github.com/steveh/ecstoolkit/actions/workflows/ci.yml)

This is a hard fork of the AWS [session-manager-plugin](https://github.com/aws/session-manager-plugin) as of v1.2.707.0. The primary audience is people shaped like platform engineers who want to integrate connecting to ECS in their own Go tooling, such as an in-house CLI.

It represents a significant rewrite and modernization of the original library. The main goals were to make it easy to integrate, improve code quality, remove technical debt, and address concurrency and maintainability issues. 

## Changes Since Upstream 

* Removed packaging tooling and AWS CLI plugin capabalities.
* Removed vendored code.
* Removed Windows support and its dependencies (I have no Windows systems to test on).
* Removed deprecated and unusued code.
* Replaced unmaintained UUID library with `google/uuid`.
* Replaced logging with `log/slog`.
* Upgraded to AWS SDK for Go v2.
* Removed global state and `init()` functions.
* Fixed data races and added mutexes/atomic where required.
* Fixed most `golangci-lint` errors.
* Removed direct printing to stdout and use of `os.Exit()`.
* Refactored and simplified how sessions are established.

## Usage

Three packages are public. Everything else is under `internal/`.

| Package    | Use                                                                                                                                |
| ---------- | ---------------------------------------------------------------------------------------------------------------------------------- |
| `cluster`  | Describe, deploy, restart and scale services; list and run tasks; list and retag task definitions. Methods return AWS SDK types. |
| `executor` | Open a shell or forward a port to a container in a running task, and wait for its Execute Command agent.                         |
| `log`      | The `slog` levels the toolkit logs at, including `LevelTrace`.                                                                   |

`cluster` and `executor` do not depend on each other. Both take an `aws.Config` and a `*slog.Logger`. A session reads input and writes output through `executor.IO`; its zero value uses `os.Stdin` and `os.Stdout`.

The toolkit installs no signal handlers. To end a session, cancel the context passed to `Shell` or `PortForward`: the session ends the remote session and the call returns `ctx.Err()`. To end it on Ctrl-C, pass a context from `signal.NotifyContext`. A shell with a terminal on stdin runs in raw mode, so Ctrl-C reaches the remote process as input rather than as a signal.

See [usage_test.go](usage_test.go) for examples.

## Testing

`mise run check` runs the linter, a mock freshness check and the tests with the race detector. Regenerate mocks with `mise run generate`. Name each test for the behaviour it checks, and prefer table-driven tests.

Mutation testing: `mise run mutation` runs [gremlins](https://gremlins.dev). Mark an unkillable mutant with `//nomutant:<type> <reason>`. `/kill-mutants` adds tests one function at a time.

## Contributing

I'm very happy to accept changes that would improve `ecstoolskit`'s usefulness as a library.
If someone wants to maintain Windows support that would be great too.

## License

Apache License. Original source copyright 2018 Amazon.com, Inc. or its affiliates.

I've pulled some changes from unmerged pull requests, which hopefully preserved the original authors when cherry-picking.

There is no vendored code in this fork. Third party dependencies are as shown in [go.mod](go.mod).
