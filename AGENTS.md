# AGENTS.md — ieee20305ctl

## What this is

Command-line tool for IEEE 2030.5 built on [go-ieee20305](https://github.com/otfabric/go-ieee20305): act as a device, serve and operate a test server, check certificates. Pure Go, one binary. Profile: **cli**.

## Organisation standards

This repository follows **otfabric/engineering policy 1.11**, profile **cli** (`.otfabric/policy.yaml`, mode `enforce`). Where this file and the organisation standards disagree, this file wins here — say so in your report.

## Where the truth lives

| Question | Source |
|---|---|
| Exit codes (script-facing API) | docs/exitcodes.md |
| JSON output contract | docs/json-output.md |
| Commands and usage | README.md |
| How to contribute | CONTRIBUTING.md |
| Protocol behaviour | go-ieee20305 |
| Release history | RELEASE.md (`## vX.Y.Z` … `---`) |

## Hard rules

1. Exit codes and JSON output are a public contract: a change is called out in RELEASE.md and documented in docs/exitcodes.md or docs/json-output.md.
2. Never lower `COVERAGE_MIN` or the CI `coverage-min`, add lint suppressions without a reason, or skip or delete tests to make CI pass.
3. Never invent protocol semantics or claim interoperability or conformance beyond recorded evidence; protocol questions go to go-ieee20305.
4. `github.com/otfabric/*` dependencies are pinned to released tags; no committed `replace` directives.
5. The operator commands that change what devices receive (`server issue-control`, `cancel`, `set-default`) and `client delete` require `--yes` (exit 2 otherwise), as docs/exitcodes.md lists. A new command that changes what devices receive or deletes a resource requires it too; the other client commands that write (`client put`, `post` and the like) do not.

## Commands

| When you change… | Run |
|---|---|
| anything | `make check` |
| the command line, exit codes or `main` | `make e2e` (builds the binary and runs it) |

## Definition of Done

`make check` green; tests for new commands, error paths included; exit codes and JSON documented; RELEASE.md section for user-visible changes.

## Git and releases

Branches and PRs. Do not push to `main`, tag or run the Release workflow unless the maintainer asks in the session.
