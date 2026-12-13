# ieee20305ctl Releases

Releases are cut with the `Release` workflow (semantic versioning, annotated
tag, GitHub release with binaries for every platform). The section of the
version below, up to the `---` that ends it, is the release's notes.

## v0.12.2

**Date:** 2026-12-13
**Previous release:** v0.12.1

Documentation only: the code and the libraries (go-ieee20305 v0.18.1,
go-ieee20305/tlsccm v0.8.0) are those of v0.12.1. No command, flag, exit
code or JSON field changes.

### Documentation

- `docs/guide.md` sections 10 (GridAPPS-D, CCM_8) and 11 (Envoy,
  CSIP-AUS) recorded again on 2026-12-13 with ieee20305ctl v0.12.1 against
  ieee20305-interop v0.4.7 (GridAPPS-D v0.20.0, Envoy v2.6.0); README.md
  and SECURITY.md name the new date and versions.
- Section 11 ends with `client run` under `--profile csipaus`: the agent
  schedules the controls and the tariff intervals, starts those that apply
  now and posts their Responses.

---

## v0.12.1

**Date:** 2026-12-13
**Previous release:** v0.12.0

Built on go-ieee20305 v0.18.1 (was v0.18.0) and go-ieee20305/tlsccm v0.8.0 (was v0.7.0). No command, flag, exit code or JSON field changes.

### Fixed

- **`client run --profile csipaus` follows the tariffs of the server.** With go-ieee20305 v0.18.0 its agent skipped every TariffProfile of CSIP-AUS, so `client run` wrote no `price` event and posted no PriceResponse (go-ieee20305 RELEASE.md, v0.18.1). Against the Envoy server of ieee20305-interop v0.4.6 (csip-aus fixture) it now writes the three tariff intervals of the fixture as scheduled, the two that apply now as active, and their Responses; before, no `price` event.

### Changed

- go-ieee20305/tlsccm v0.8.0 keeps room in a listener's log for refused connections and failed handshakes (its RELEASE.md, v0.8.0). `server start --ccm8` gives its listener no Logger (`cmd/server/root.go`), so nothing changes for it.

### Tests

- `cmd/cmd_test.go` `TestCSIPAUS`: the seed has a tariff, and `client run` under `--profile csipaus` writes an active `price` event. Against v0.12.0 it writes none.

---

## v0.12.0

**Date:** 2026-12-05
**Previous release:** v0.11.0

Built on go-ieee20305 v0.18.0 (was v0.16.0; its v0.17.0 fixes GHSA-wrc5-8497-9hj3) and go-ieee20305/tlsccm v0.7.0 (was v0.6.0), which fixes GHSA-pxh7-w6m6-hjvq for `server start --ccm8`. One flag is added and one deprecated; no exit code changes. The behaviours below change with the libraries (go-ieee20305 RELEASE.md, v0.17.0 and v0.18.0; go-ieee20305/tlsccm RELEASE.md, v0.7.0). go-ieee20305 v0.18.0 moves the `Metrics`, `Logger` and `RetryPolicy` of a `client.Client` off the goroutine of its calls. The tool sets none of them (`internal/conn/conn.go`), so nothing changes for it.

### Breaking

- **`server start`: secure default: an aggregator registers only the devices the seed assigns it (`managed_by`).** Its post of the EndDevice of any other LFDI is refused with 403 (exit 6 for `client post`). Before, an aggregator could register any device the seed did not name, by first claim, unless `--assigned-devices-only` was given.
  - **`--aggregator-first-claim`** (new, off) restores first-claim enrolment, for CSIP-AUS open enrolment only. **Warning:** with it, any aggregator can register, and from then on act for, any LFDI the seed does not name; neither the device nor another aggregator can take it back. Use it only for aggregators every party trusts, and name the devices of other parties in the seed.
  - **`--assigned-devices-only`** is deprecated: it is the default; set, it overrides `--aggregator-first-claim`.
  - Who notices: a deployment whose aggregators enrol devices the seed does not name. Name them in the seed with `managed_by`, or add `--aggregator-first-claim`.
- **`server start`: stopping lets the server finish the event-status writes, the `event_status` records and the notifications queued, for one second at most.** What is left is discarded; the `event_status` records not written are counted in the last `event_transitions_dropped` record (go-ieee20305 v0.17.0). Requests that come while it stops are answered 503.
- **`client run`: stopping lets the agent's handlers take the events queued for one second at most**, so that their Responses are posted; the `client run` bound of 5 s is unchanged. The agent's `Metrics.OnResponse` now runs on its observation goroutine: a `response` record can follow the post of the Response (go-ieee20305 v0.17.0).
- **`server start --ccm8`: the listener of go-ieee20305/tlsccm v0.7.0 calls a connection's `RemoteAddr` and `Close` on that connection's goroutine, never on the goroutine that accepts.** A panic in one ends that connection only and is logged at Warn. `HandshakeTimeout` (10 s) now bounds `RemoteAddr` and the handshake together. The tool's connections return from both at once (`internal/conn/limit.go`), so only the order in which connections of one source over its share are refused can differ (go-ieee20305/tlsccm RELEASE.md, v0.7.0; GHSA-pxh7-w6m6-hjvq).

### Changed

- go-ieee20305 v0.18.0 (was v0.16.0) and go-ieee20305/tlsccm v0.7.0 (was v0.6.0). SECURITY.md names both and the aggregator default; docs/server-config.md and docs/commands.md the flags; docs/json-output.md what `event_transitions_dropped` counts when the server stops.

### Tests

- `cmd/cmd_test.go` `TestAggregatorFirstClaim` (was `TestAssignedDevicesOnly`): an aggregator's post of an EndDevice the seed does not name is refused by default and with `--assigned-devices-only` (exit 6), and accepted with `--aggregator-first-claim` alone. Against v0.11.0 the default accepts it, and the flag does not exist.
- The whole suite, with `-race`, and the e2e suite, against go-ieee20305 v0.18.0 and go-ieee20305/tlsccm v0.7.0.

---

## v0.11.0

**Date:** 2026-12-05
**Previous release:** v0.10.0

Built on go-ieee20305 v0.16.0 (was v0.14.0); go-ieee20305/tlsccm stays at v0.6.0. No command, flag or exit code changes. The behaviours below change with the library (go-ieee20305 RELEASE.md, v0.15.0 and v0.16.0).

### Breaking

- **`server start`: a device's post of mirror readings that would create or update more than 4096 items is refused with 413**, and stores nothing (go-ieee20305 v0.16.0). Before, the readings beyond the list limits were trimmed after the post.
- **`server start`: the `event_status` records of different events may come in another order than before.** Those of one event keep their order (go-ieee20305 v0.16.0).
- **`client run`: the agent reports its polls and log records from a queue of its own** (go-ieee20305 v0.15.0). The `poll`, `poll_failed` and `start_failed` records can follow the end of the agent's run. When `client run` stops it now waits for them, within its bound of 5 s, before it writes the last records. When the agent's queue of 64 was full, a new `observations_dropped` record (`dropped`, `message`) says how many it did not write.
- **`client run --notify-listen`: a notification of a subscription whose previous notification is still being handled is answered 503 at once** with `Retry-After: 1`, and the server sends it again (go-ieee20305 v0.15.0). Before, it waited for its turn.
- **`client run`: the handlers of the assignments and the default control run on a goroutine of the agent's own**, and a poll waits for them at most 10 s (go-ieee20305 v0.15.0). The handlers of ieee20305ctl only queue a record, so they return at once.

### Changed

- go-ieee20305 v0.16.0 (was v0.14.0). SECURITY.md names v0.16.0 and the bound of a post of mirror readings; docs/json-output.md the `observations_dropped` record and when the `poll` records are written.

### Tests

- `cmd/client/close_test.go` `TestCloseAgentIsBounded`: callbacks of the agent that end within the bound are waited for and not reported as abandoned, and the agent's dropped records give an `observations_dropped` record. Against v0.10.0 it fails: the callbacks still running at `Close` are reported as abandoned at once, and there is no `observations_dropped` record.
- The whole suite, with `-race`, against go-ieee20305 v0.16.0.

---

## v0.10.0

**Date:** 2026-12-05
**Previous release:** v0.9.0

`server start` and `client run` write their records on a goroutine of their own, so a standard output that does not keep up (a pipe whose reader stopped, a paused terminal) no longer holds up the server or the agent. Both stop within bounds and report what they abandon. `server start` also reports the event-status changes go-ieee20305 did not record. No command, flag or exit code changes. Built on go-ieee20305 v0.14.0, as before.

### Breaking

- **`server start`, `client run`: records that standard output does not keep up with are dropped and counted.**
  - Up to 1024 records wait for standard output. A record beyond that is dropped, and a new `events_dropped` record (`dropped`, `message`) is written before the next one.
  - When the command stops, it waits at most 2 s for the records still queued. Standard error then names those not written (`ieee20305ctl: <n> records not written: the output did not keep up`).
  - Before, every record was written under one lock shared by the whole process, on the goroutines of go-ieee20305 that serve every device: request handling, in-band registration, the notifier and the writer of event statuses. A standard output that took nothing stopped them all, and kept the command from returning.
- **`server start` stops gracefully, within bounds.**
  - First, it stops accepting connections and waits at most 5 s for the requests in progress. Before, it closed their connections at once.
  - Then it waits at most 5 s for the server's background work.
  - What it abandons is recorded as a `warning` record: requests whose connections were closed, a server that did not stop, and callbacks still running.
- **`client run` waits at most 5 s for the agent when it stops.** An agent that does not stop in time, and callbacks still running, are recorded as `warning`.

### Added

- **`server start`: `event_transitions_dropped` records.** go-ieee20305 counts the event-status changes it stored but did not report to the CLI, because 256 waited to be reported (`Stats.DroppedEventTransitions`, since v0.12.0). The count is checked every second and once more when the server stops; a record with the increase (`dropped`) is written whenever it has grown.

### Documentation

- docs/json-output.md: the records' queue, `events_dropped`, `event_transitions_dropped`, and the `warning` records of the stop. The help of `server start` names the two new records.

### Tests

- `cmd/blocking_output_test.go`:
  - `TestC01ServerBlockingStandardOutput`: with a standard output that takes nothing, `server start --log-requests` answers `client dcap` four times, then stops within its bounds once interrupted and names the records not written. Against v0.9.0 it fails: the server does not answer.
  - `TestC01ClientRunBlockingStandardOutput`: with a standard output that takes nothing, `client run --polls --duration 3s` returns within its bounds and names the records not written. Against v0.9.0 it fails: `client run` does not return.
- `cmd/server/stopping_test.go`:
  - `TestStoppingIsBounded`: a server that does not stop is abandoned after its bound and said so; callbacks still running are counted.
  - `TestStoppingDrainIsBounded`: a request in progress delays the stop by its bound at most.
  - `TestEventTransitionsDroppedReported`: the dropped event transitions are reported as they grow, and at the stop. v0.9.0 has no such record.
  - Also `TestStartWritesThroughTheQueue`, `TestStartOutputFails` and `TestStartAdvertise`.
- `cmd/client`: `TestCloseAgentIsBounded`, `TestAgentMetricsPolls`; `cmd`: `TestClientRunOutputFails`.
- `internal/emit`: `TestWriterDropsAndCounts`, `TestWriterCountsAtTheEnd`, `TestWriterCloseIsBounded`, `TestWriterOutputFails`.

---

## v0.9.0

**Date:** 2026-12-04
**Previous release:** v0.8.1

Built on go-ieee20305 v0.14.0 (was v0.9.1) and go-ieee20305/tlsccm v0.6.0 (was v0.4.0), which close four published security advisories of `server start`. The operator commands exit 6, not 10, when the running server refuses a change it could not make in time. No command, flag or JSON field changes.

### Security

- [GHSA-g6fm-628r-pv6c](https://github.com/otfabric/go-ieee20305/security/advisories/GHSA-g6fm-628r-pv6c) (go-ieee20305 v0.4.0 to v0.9.1, fixed in v0.10.0): a panic on the notification path ended the `server start` process. It now ends that delivery only; it is logged and recorded as `notification_failed`, and the subscription stays.
- [GHSA-p9g8-9pp2-pg83](https://github.com/otfabric/go-ieee20305/security/advisories/GHSA-p9g8-9pp2-pg83) (go-ieee20305 v0.4.0 to v0.10.0, fixed in v0.11.0): a device could point its subscriptions at a listener that stalls and hold every notification worker of `server start`, so that no other device was notified. A device, or an aggregator together with every device it manages, now has 2 of the 16 workers, and waits for one 30 s at most.
- [GHSA-r74g-66rp-333v](https://github.com/otfabric/go-ieee20305/security/advisories/GHSA-r74g-66rp-333v) (go-ieee20305 v0.4.0 to v0.10.0, fixed in v0.11.0): through an aggregator, one device could make `server start` hold resources without bound, since every device the aggregator managed had a budget of its own and the number of devices it registered had no bound. The advisory's other two items were fixed in go-ieee20305 v0.7.0, before ieee20305ctl v0.8.0.
- [GHSA-f5jv-2ghv-r823](https://github.com/otfabric/go-ieee20305/security/advisories/GHSA-f5jv-2ghv-r823) (go-ieee20305/tlsccm v0.3.0 to v0.4.1, fixed in v0.5.0): unauthenticated peers could exhaust the listener of `server start --ccm8` through failing or pending TLS handshakes, so that devices were closed at once.

### Breaking

- **The operator commands exit 6 when the running server refuses a change** (`server issue-control`, `cancel`, `set-default`, `provision`, `register`, and the control socket). From go-ieee20305 v0.14.0 a change waits for the other changes of the same device, list or resource only within its 30 s on the server, and then fails without having changed anything; it is `refused` with `unavailable`, and may be sent again. A change the server refuses as conflicting with one in progress is `refused` with `conflict`. Both were exit 10 (`internal`, `internal_unexpected`). docs/exitcodes.md and docs/server-config.md say so.
- **`server start --ccm8`: at most 64 connections of one source are in their TLS handshake at once** (an IPv4 address, or the /64 of an IPv6 address; tlsccm v0.5.0). One more is closed at once, where it waited for a place under `--max-connections` before. Clients behind one address (a NAT, a load generator) that open more than 64 connections within a handshake's time see some closed. Without `--ccm8` nothing changes.
- **`server start`: an aggregator registers at most 1000 devices the seed does not name** (403 beyond), and it and every device it manages share one resource budget (100000 resources) and one share of the notification workers (go-ieee20305 v0.11.0). Before, each device had a budget and a share of its own, and their number had no bound. The devices the seed assigns an aggregator (`managed_by`) do not count against the 1000.
- **`server start`: an `event_status` record is written after the server has stored the status**, on a goroutine of the library's own (go-ieee20305 v0.12.0). Before, it was written first, and the server waited for it before storing the status. When the server's writer of statuses falls behind, an event's statuses not yet written may be replaced by its latest, and only that one is recorded; beyond 256 records waiting, more are not recorded. The statuses are stored all the same (docs/json-output.md).

### Changed

- `server start`: a notification that finds no free notification worker within 30 s fails, is recorded as `notification_failed` with a message that says so, and is sent again later with the resource as it is then (go-ieee20305 v0.10.0). Before, it waited for a worker without a bound.
- `server start`: changes of different devices no longer wait for each other's registration (go-ieee20305 v0.14.0).
- `server start --advertise`: stopping waits for the DNS-SD transport one second at most; `client discover` ends at `--wait` without waiting for it (go-ieee20305 v0.13.0 and v0.14.0).
- `client run`: when it ends, the agent no longer waits for an event handler or a metering post in progress (go-ieee20305 v0.12.0).
- SECURITY.md names go-ieee20305 v0.14.0 and tlsccm v0.6.0, and lists the handshake bound of `--ccm8` and the bounds of an aggregator.

### Tests

- `cmd/server/listener_test.go`: `TestCCM8ListenerCloseWithEverySlotHeld` (the listener of `server start --ccm8`, with `--max-connections 1` held by a served connection and a peer waiting for it: `Close` returns at once, `tlsccm.AbandonedCallbacks` is 0, `Accept` and a second `Close` return `net.ErrClosed`; with a connection limit whose `Close` does not end the wait for a slot, `Close` fails with `ErrTimeout` after a second), `TestCCM8ListenerShareOfASource` (70 peers of one address that send nothing: 64 are held, 6 closed at once), `TestListenerWithoutCCM8`, `TestCCM8ListenerConfiguration`, `TestStartListenerFails` (`server start` fails with `invalid_certificate` and closes its address when the listener cannot be made).
- `internal/site/events_test.go`: `TestEventStatusRecordAfterTheWrite` (a read of the control from its `event_status` record finds the new status; on go-ieee20305 v0.11.0 it finds the old one).
- `internal/site/control_socket_test.go`: `TestReplyError` (the kinds, codes and exit codes of the library's errors on the control socket).

---

## v0.8.1

**Date:** 2026-11-30
**Previous release:** v0.8.0

Built on go-ieee20305 v0.9.1 (was v0.8.0); go-ieee20305/tlsccm stays at v0.4.0. No command, flag, exit code or JSON field changes.

### Changed

- Built on go-ieee20305 v0.9.1 (was v0.8.0) (go-ieee20305 RELEASE.md, v0.9.0 and v0.9.1), the library's release for otfabric/engineering policy 1.7; v0.9.1 adds tests only. What reaches the tool:
  - `server start --log-requests`: a request whose handling panicked or ended its goroutine before anything was written is recorded with `code` 0, not 200 (net/http closes that connection). Without `--log-requests` such a request was not recorded before and is not now (only codes of 500 and above are).
  - `server start`: a callback the server is given (the request hooks, the notification URI check, the event metrics) that panics or ends its goroutine is logged and the server goes on; before, such a panic on the notifier's goroutine ended the process, and a `runtime.Goexit` in the event metrics stopped the writing of event states.
  - `client run`: the agent posts no Started or Completed Response after an event handler that failed. ieee20305ctl's handlers write the transition's record and return nil, so the Responses it posts are unchanged.
- The library's new server `Authorizer`, its decision and request reports and the client's notification report are not used by the tool.

### Build

- The release workflow uses `otfabric/.github` go-binary-release.yml v3.9.0 (was v3.8.0), which refuses draft release notes.

---

## v0.8.0

**Date:** 2026-11-15
**Previous release:** v0.7.1

Adds three connection-limit flags, on by default (256 and 64), and a record of `client subscribe`, gives `server start` read, write and idle timeouts, and checks DER control settings against the ranges IEEE 2030.5 gives them. The operator commands exit 5 or 130, not 4, when the control socket does not reply in time or the wait is interrupted. Still built on go-ieee20305 v0.8.0 and go-ieee20305/tlsccm v0.4.0.

### Breaking

- **The operator commands exit 5 or 130 when the control socket does not reply, as docs/exitcodes.md says.** `server devices`, `get`, `issue-control`, `cancel`, `set-default`, `provision` and `register` exit 5 when the control socket took the request and gave no reply within `--timeout`: `outcome_unknown` for the commands that may have changed the server, `request_timeout` for `devices` and `get`. Ctrl-C while waiting exits 130 at once. Both were exit 4 (`control_socket_failed`), which is now only for a socket that cannot be opened or that closes without a reply (docs/server-config.md). A script that treated exit 4 as "the request may have been applied" checks for 5 now; there is no option for the old exit code.
- **Connections are limited by default:** `server start` serves at most 256 connections at once, and the notification listeners of `client subscribe` and `client run` at most 64; a further connection waits until one closes. Before, there was no limit. To keep the old handling, give `--max-connections 0`, `--listen-max-connections 0` or `--notify-max-connections 0`.

### Added

- `server start --max-connections N`, `client subscribe --listen-max-connections N` and `client run --notify-max-connections N`: at most N connections are open at once, TLS handshakes included; more wait until one closes. 0 is no limit; a negative N is invalid input (exit 3). The defaults are under Breaking.
- `client subscribe` writes a `notifications_dropped` record, with the new field `dropped`, when notifications of its subscription did not fit its queue of 16; it is written after the next notification, or when the command ends (docs/json-output.md).
- SECURITY.md: the threat model, the defaults and how to weaken them, the resource limits and the known limitations.

### Changed

- `server start`: a connection must send its whole request within 30 s (its headers within 10 s, as before) and take its answer within 30 s; an idle keep-alive connection is closed after 2 minutes; request headers above 64 KiB are answered 431 (docs/server-config.md).
- DER control settings (`server issue-control --set`, `server set-default --set`, the `set` of a control socket request, and the seed of `server start`) are checked against the ranges of IEEE 2030.5. A value outside them is invalid input (exit 3), where it was accepted before:
  - a percentage below 0 or above 100 (below -100 for `opModFixedW` and `opModFixedV`), and `opModFixedVar`, `opModMaxLimPctVarInject` and `opModMaxLimPctVarAbsorb` outside -10000 (0) to 10000 hundredths;
  - a power, var or volt value that does not fit a power-of-ten multiplier of -9 to 9, that is, of a magnitude above 32,767 × 10^9; a value that fits is always stored with a multiplier in that range;
  - a number that is not finite.
- Every percentage with two decimals is taken, with its exact hundredths; some, such as `0.29`, were refused with "has more precision than the control holds".
- `client flow-reservation --power`: a value that does not fit a power-of-ten multiplier of -9 to 9 is invalid input (exit 3).
- Text and table output show strings that come from peers and files (hrefs, certificate subjects and names, DNS-SD names, event fields, table cells) quoted, with escapes, when they hold a character that is not printable. Printable strings, and JSON output, are unchanged.
- `server start --control-socket`: on Unix systems the socket is created without group or other permissions, and then set to mode 0600 as before.
- `client subscribe` sets aside notifications of other subscriptions before its queue, so that they no longer take its places.
- The help text of `--debug` says what it does: it shows the causes of an error, on stderr. It does not log the requests and answers of the library (docs/commands.md).
- AGENTS.md hard rule 5 names the commands that require `--yes`, as docs/exitcodes.md does: `server issue-control`, `cancel`, `set-default` and `client delete`. The commands themselves are unchanged.
- README.md and docs/guide.md date the interoperability recordings (2026-10-22, ieee20305ctl v0.2.0), and say that go-ieee20305 runs its interop suite on pull requests.

---

## v0.7.1

**Date:** 2026-11-15
**Previous release:** v0.7.0

Moves to go-ieee20305/tlsccm v0.4.0 (was v0.3.0), the CCM_8 TLS module of go-ieee20305 v0.8.0. No command, flag or exit code changes.

### Changed

- `--ccm8` (client and `server start`) is built on go-ieee20305/tlsccm v0.4.0 (go-ieee20305 RELEASE.md, v0.8.0):
  - SHA-1 handshake signatures are neither offered nor accepted, and a TLS 1.2 peer must send `signature_algorithms` (RFC 9155, as in Go 1.25).
  - The client refuses a server that picks a curve it did not offer.
  - The CCM length encoding of associated data of 65280 bytes or more follows RFC 3610; a nonce of the wrong length is refused before use.

---

## v0.7.0

**Date:** 2026-11-15
**Previous release:** v0.6.0

Moves to go-ieee20305 v0.8.0 (was v0.7.0) and adds one flag to `server start`. Exit codes are unchanged.

### Added

- `server start --assigned-devices-only`: an aggregator registers only the devices of the seed whose `managed_by` is its LFDI. Without the flag it may still register devices the seed does not name, which it then manages (docs/server-config.md).

### Changed

- Built on go-ieee20305 v0.8.0 (go-ieee20305 RELEASE.md, v0.8.0). For the tool this means:
  - The client commands refuse a document of the server that breaks the schema (an over-length string, a missing or repeated element): exit 6, `invalid_response`, as for a body that does not decode. Servers that sent such documents and worked with v0.6.0 now fail these commands (docs/exitcodes.md).
  - `client run` and `client subscribe` answer 400 to a notification that breaks the schema, and `client run` ignores notifications of subscriptions that are not its own.
  - `client run` caps the server's pollRate at 24 hours; `Retry-After` waits are capped at 24 hours, and response headers at 64 KiB.
  - `server start`: an aggregator no longer registers a device of the seed that is not assigned to it (`managed_by`), with or without the new flag.
  - `server start`: `MaxListItems` also caps a device's MirrorUsagePoints, MeterReadings, ReadingSets and FlowReservationResponses, by deleting the oldest; each notification attempt ends after one minute; deleting a subscription stops its pending notifications.
  - `server start` without `--notify-loopback` also refuses notification URIs that are IPv6 forms of refused IPv4 addresses, or hosts-file names of loopback (`ip6-localhost`, `localhost6`, …).
  - `client discover` hears only peers on the local link, and caps cached TTLs at 75 minutes.
  - `--ccm8` uses go-ieee20305/tlsccm v0.3.0; its v0.4.0 changes arrive in v0.7.1.

---

## v0.6.0

**Date:** 2026-11-15
**Previous release:** v0.5.2

Moves to go-ieee20305 v0.7.0 (was v0.6.0). No command or flag is added or changed; the library's new bounds apply with their defaults.

### Changed

- Built on go-ieee20305 v0.7.0 (go-ieee20305 RELEASE.md, v0.7.0). For the tool this means:
  - `client run` keeps at most 1,000 events of one function set; the rest of a longer list is left out, logged at warning level and counted. A week of 5-minute controls is 2,016 events.
  - The events of one poll are resolved together, so the outcome no longer depends on the order of the server's list.
  - `server start`: one device may own at most 100,000 resources (its EndDevice with its lists, DERs, mirrors with their readings, responses, subscriptions, flow reservations); a request that would create more is answered 403.
  - Code the library calls that does not return normally is logged with its stack and handled as an error, instead of ending the command.

---

## v0.5.2

**Date:** 2026-11-14
**Previous release:** v0.5.1

No change to commands or output.

### Security

- Built with Go 1.26.11 (v0.5.1 was built with 1.26.10). Go 1.26.11 fixes GO-2026-6859 in `net/http`, a crash of an HTTP/1 server through a race in the `MaxBytesReader` handling of request headers. govulncheck reports it as reachable from ieee20305ctl on 1.26.10, and not on 1.26.11.

### Changed

- CI: otfabric/engineering policy 1.6, the shared workflows v3.8.0, and one pull request workflow with a single required check.

---

## v0.5.1

**Date:** 2026-11-08
**Previous release:** v0.5.0

### Changed

- Release binaries are built with the latest Go 1.26 patch release; v0.5.0 was built with go1.26.8.

---

## v0.5.0

**Date:** 2026-11-07
**Previous release:** v0.4.0

### Summary

`version` prints one line, as every OT Fabric CLI does, or JSON with `--json`; shell completion covers PowerShell and completes the values of every flag that has a fixed set of them, and files by type.

### Added

- `version --json` (and `version` with `IEEE20305CTL_FORMAT=json`): one object `{"name","version","tag","commit","built","libraries","go","platform"}`, every key present; `libraries` lists the OT Fabric libraries of the build (`go-ieee20305`, `go-ieee20305/tlsccm`) with their versions.
- Completion of the values of `--profile`, `--edition`, `--role` (`server provision`), `--usage` (`cert verify`) and `--status` (`client respond`), next to `--format`. The flags that take a certificate, key, seed or XML document complete files of that type (`--cert`, `--key`, `--ca`, `--listen-cert`, `--listen-key`, `--config`, `--output`, `--file`, `--capability`, `--settings`, `--status` of `client der put`, `--availability`), as do the arguments of `validate` and `cert inspect|lfdi|verify`; `cert generate --out` completes directories. Addresses, numbers and hrefs no longer complete file names.

### Changed

- `version` prints one line: `ieee20305ctl 0.5.0 (tag v0.5.0, commit <sha>, built <date>, go-ieee20305 0.6.0, go-ieee20305/tlsccm 0.3.0, go1.26.10, linux/amd64)`, instead of one line per field. The version has no leading `v`; a build without a tag leaves out the tag; a development build (also a pseudo-version) is `dev`, with the commit Go embeds (`-dirty` when modified). Scripts that read the old `ieee20305ctl version: …` line need `version --json`.
- `make build` and `make e2e` inject the full commit SHA, and a version and tag only when HEAD is exactly on a tag (otherwise the binary reports `dev`).

---

## v0.4.0

**Date:** 2026-11-05
**Previous release:** v0.3.2

### Summary

A SAST review (gosec, opengrep) and hostile-peer tests. Built on go-ieee20305 v0.6.0. The notification listener is stricter; see Security.

### Security

- `client subscribe` and `client run --notify-listen`: the notification listener took notifications from any peer, with no certificate or with a device certificate of the same CA, so anyone who reached it could post controls the agent acts on. It now requires a server certificate (serverAuth) of the device's CAs. `--listen-allow-anonymous` (subscribe) and `--notify-allow-anonymous` (run) also take peers without a certificate, as GridAPPS-D posts. The check now runs on resumed TLS sessions too.
- The listener has a 10 s body timeout and a 1 min idle timeout. A peer that stalled a body held the connection open for as long as it liked.
- `client subscribe` reports only notifications of the subscription it made.
- `cert generate` no longer writes through a symlink at an output path. A dangling link at `device-1.key` sent the private key to the link's target. Files are written to a temporary file and renamed, with mode 0600, certificates included (they were 0644). The output directory is 0750.
- `server start` deleted whatever was at `--control-socket`. It now removes only a socket and refuses anything else (exit 4, `control_socket_failed`).

### Fixed

- An infinite power in `--set` or a seed (`opModExpLimW=Inf`, `.inf`) looped forever. It is now an error.
- `client flow-reservation`: `--duration-requested` above 65535 s wrapped (a UInt16 of seconds), and a `--duration` under a second posted an interval of 0 s. Both are now exit 3.
- Durations on the wire are clamped to 0..2^32-1 s instead of wrapping.
- Server times beyond the year 9999 made `client controls`, `pricing` and `run` exit 10 (`json_encode_failed`). They are clamped to 9999-12-31.
- `client pricing`, `controls` and `programs` read at most 5000 list items in all (exit 6 beyond). Lists within lists were bounded only one by one.
- `client run` writes a `start_failed` record while the agent cannot start. Before, the stream stayed empty.
- `--url` in host[:port] form is checked (exit 3). `u.example/dcap` became `https://u.example/dcap:443/dcap`.
- A seed with a second YAML document, or a tariff interval of no positive duration, is refused.
- An invalid environment variable is reported in the `--format` asked for.

### Changed

- go-ieee20305 v0.6.0, golang.org/x/crypto v0.58.0, shared workflows v3.3.1, `go fix` applied.

---

## v0.3.2

**Date:** 2026-10-31
**Previous release:** v0.3.1

### Changed

- Built on go-ieee20305 v0.5.4, whose client refuses links and redirects that carry userinfo or match the server's host only through Unicode case folding.

---

## v0.3.1

**Date:** 2026-10-31
**Previous release:** v0.3.0

### Fixed

- A seed duration in seconds too large for `time.Duration` wrapped silently. It is now an error.
- Built on go-ieee20305 v0.5.3.

---

## v0.3.0

**Date:** 2026-10-30
**Previous release:** v0.2.1

### Summary

**Breaking for scripts:** the exit codes follow the OT Fabric organisation table (ADR-0006 of otfabric/engineering). Nothing else changes in the commands.

### Exit codes

| Case | Old | New | JSON error |
|---|---|---|---|
| `context_canceled` (interrupted before a result) | 10 | 130 | kind `interrupted`, was `internal` |

Every other exit code is unchanged. See [docs/exitcodes.md](docs/exitcodes.md).

### Environment

`IEEE20305CTL_FORMAT` is now the canonical name of the format variable; `IEEE20305CTL_OUTPUT_FORMAT` stays accepted, and `IEEE20305CTL_FORMAT` wins when both are set.

---

## v0.2.1

**Date:** 2026-10-23  
**Previous release:** v0.2.0

### Summary

On go-ieee20305 v0.5.2 and tlsccm v0.3.0: the binary no longer contains a
fork of `crypto/tls`, and takes the fixes of the library.

### Changed

- **tlsccm v0.3.0:** the CCM_8 cipher suite of `--ccm8` comes from a copy of
  Go 1.22.0's `crypto/tls` inside tlsccm, reviewed against every
  `crypto/tls` vulnerability Go has published since; the ALPN error quotes
  the client's protocols (GO-2025-4008).
- **go-ieee20305 v0.5.2:** `client run` takes the default control of the
  program of highest precedence also when another program has no controls;
  `server start` fails when its store fails at startup, and answers 500,
  not 400, for a response it cannot encode.

---

## v0.2.0

**Date:** 2026-10-23  
**Previous release:** v0.1.0

### Summary

ieee20305ctl does all of IEEE 2030.5 now, in both roles, on
[go-ieee20305](https://github.com/otfabric/go-ieee20305) v0.5.1: a device
that reads, registers, answers, reports and subscribes, a device agent, a
seeded server an operator acts on while it runs, and certificate tools. The
command line, the JSON output and the exit codes follow the other otfabric
tools (ocppctl, modbusctl, dnp3ctl), and a guide shows every scenario with
real output, against its own server and the GridAPPS-D and Envoy servers.

**Upgrade notes**

- `--output`/`-o` is now `--format` (`text`, `table`, `json`; or
  `IEEE20305CTL_FORMAT`).
- JSON results are the result itself, not `{"status", "data"}`; a failure is
  `{"error": {"kind", "code", "message"}, "ieee20305": {…}}`
  ([docs/json-output.md](docs/json-output.md)).
- Exit codes are those of the other tools: 2 usage, 3 invalid input, 4
  transport, 5 timeout, 6 refused or protocol, 10 internal
  ([docs/exitcodes.md](docs/exitcodes.md)). An invalid document of `validate`
  is 3 (was 5); a PIN mismatch is 6 (was 1).
- The client connects to `--url` (an `https://` URL, or `host[:port]`)
  instead of `--host` and `--dcap`, and `--ca` is required.
- `client discover` browses DNS-SD; what it did is now `client dcap`.
- `cert` JSON fields are snake_case (`not_before`, `is_ca`, …); the SFDI is
  a string.

### Added

- **Device:** `client dcap`, `time`, `register` (unchanged in purpose),
  `get`, `walk`, `programs`, `controls`, `respond`, `der show`, `der put`,
  `report`, `log-event`, `pricing`, `flow-reservation`, `put`, `post`,
  `delete`, `subscribe` (an HTTPS listener that streams notifications),
  `connection-point` (CSIP-AUS), and `discover` (DNS-SD).
- **Device agent:** `client run` registers, polls, schedules the events of
  every function set with primacy, supersession and randomization, posts
  the Responses they ask for, mirrors metering (`--report-power`) and
  subscribes (`--notify-listen`), and streams each step.
- **Server:** `server start` serves every resource of the WADL from a YAML
  or JSON seed: devices with PINs, editions and roles (device, aggregator,
  operator), DER programs with defaults and controls, tariffs; in-band
  registration, notifications, CSIP-AUS (`--profile csipaus`), CCM_8
  (`--ccm8`), DNS-SD (`--advertise`); a record per thing that happens.
  `server generate-config` writes a commented seed
  ([docs/server-config.md](docs/server-config.md)).
- **Operator:** `server devices`, `get`, `issue-control`, `cancel`,
  `set-default`, `provision`, `register`, through a control socket
  (`--control-socket`) that speaks JSON lines; changes need `--yes`.
- **Certificates:** `cert verify` checks a chain as an IEEE 2030.5 peer
  does; `cert generate --hmn` gives device certificates a
  HardwareModuleName, which `cert inspect` shows.
- **Everywhere:** `--format text|table|json`, JSON Lines for streams,
  environment variables for every connection flag (`IEEE20305CTL_URL`, …),
  `--ccm8`, `--profile csipaus`, `--edition 2018|2023`, `--debug`.
- **Docs:** a [guide](docs/guide.md) of common scenarios with real output,
  and a README in the form of the other tools.

### Quality

- The tests run the real command tree against a server they start, for
  every command and format and the error paths; coverage 85.3% with the
  race detector, enforced by `make check`.
- Checked by hand against the GridAPPS-D server (CCM_8, CSIP) and the Envoy
  server (CSIP-AUS) of ieee20305-interop v0.2.0. Running it against them
  found a bug of go-ieee20305 (a ResponseList with a DERControlResponse
  answered 500), fixed in v0.5.1.

---

## v0.1.0

**Date:** 2026-10-22  
**Previous release:** none

### Summary

First release. ieee20305ctl is a command-line tool for **IEEE 2030.5**
(Smart Energy Profile 2.0) built on [go-ieee20305](https://github.com/otfabric/go-ieee20305)
v0.2.0: a test PKI with IEEE 2030.5 device identities, offline validation of
IEEE 2030.5 and CSIP-AUS documents, and discovery of a server's resources over
mutual TLS.

### Highlights

- **`cert generate`:** A test PKI for mutual TLS: a CA, a server certificate
  for **`--server-name`** (host names and IP addresses, `localhost` and
  `127.0.0.1` by default) and **`--devices`** device certificates, all ECDSA
  P-256, as PEM files in **`--out`** with owner-only PKCS #8 keys. Existing
  files are kept unless **`--force`**. Prints the LFDI and SFDI of every
  certificate.
- **`cert inspect`** and **`cert lfdi`:** Subject, issuer, validity, public
  key, names and key usages of a PEM or DER certificate, and its LFDI and SFDI
  (the SFDI check digit as IEEE 2030.5 defines it).
- **`validate`:** Decodes IEEE 2030.5-2023 documents, or CSIP-AUS v1.3
  documents with **`--profile csipaus`**, and checks the constraints of the
  schema: cardinalities, string and binary lengths, numeric ranges and
  patterns. Exit status 5 when a document is invalid.
- **`client discover`:** Connects with the device certificate (**`--host`**,
  **`--cert`**, **`--key`**, **`--ca`**, **`--dcap`**, **`--timeout`**),
  retrieves the DeviceCapability resource and lists the function sets it
  links to, with hrefs and list sizes.
- **Output:** **`-o text|table|json`**; JSON results in the envelope of
  `docs/json-output.md`, and the exit codes of `docs/exitcodes.md` (0 to 5):
  a connection failure is 3, a certificate refused by either side 4.

### Limitations

- IEEE 2030.5 requires the cipher suite TLS_ECDHE_ECDSA_WITH_AES_128_CCM_8,
  which Go does not implement. The client offers the other ECDHE-ECDSA
  suites; a server that accepts only CCM_8 refuses the connection.
- `validate` does not report a required element or attribute that is absent:
  it decodes to its zero value.
- `client register`, `programs`, `controls` and `report`, and `server`, are
  not implemented yet.

---
