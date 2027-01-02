<p align="center">
  <img src="internal/admin/static/icon.png" alt="White Gopher" width="256" height="256">
  <br><br>
  <i>"Oh dear! Oh dear! I shall be too late!"</i><br>
  — White Gopher, probably
</p>

# White Gopher

A CalDAV and CardDAV server in pure Go: one static binary plus MariaDB/MySQL.
MIT licensed. Clean-room: implemented from the RFCs and observed client
behavior, not from the source of any other CalDAV/CardDAV server.

**Status: verify real-client compatibility for your environment.** The automated
suite is extensive, but it does not establish compatibility with every client.
**Help in testing multiple clients is appreciated. If you want to help, fork this repository, fill out the [client testing checklist](docs/client-testing.md) with exact client/OS versions and evidence links (you do not need to test everything at once) and submit a pull request.**
See [docs/features.md](docs/features.md) and the
[client testing checklist](docs/client-testing.md).

## What it does

Calendars (events, tasks) and address books over CalDAV/CardDAV with Basic auth
and per-device app passwords; sync (`sync-collection`), queries (including
partial data and `expand`) and free-busy; invitations and replies between
users, by email with outsiders in both directions (scheduling, RFC 6638, iMIP);
sharing between users, read-only or read-write, with optional invitations and
read-only public links; a web admin UI with two-factor sign-in, password
reset by email and single-use self-registration invite links; quotas, rate
limiting, access log and Prometheus metrics; per-account data export for GDPR
requests; and a generic importer with a documented format for
migrating from other servers (converters: [whitegopher-contrib](https://github.com/Top-Ranger/whitegopher-contrib)).

## Documentation

| Document | Contents |
|---|---|
| [docs/deployment.md](docs/deployment.md) | install, systemd, TLS proxy, clients, migration, backups, security, troubleshooting |
| [docs/configuration.md](docs/configuration.md) | every config option, CLI command, environment variable and endpoint |
| [docs/features.md](docs/features.md) | what works, and the known limits of each area |
| [docs/data-format.md](docs/data-format.md) | the import/export data format, for writing converters from other servers and for GDPR exports |
| [docs/client-testing.md](docs/client-testing.md) | checklist, test data and evidence template for real-client verification |
| [docs/time-handling.md](docs/time-handling.md) | current architecture, semantics, limits, and design decisions for floating-time and timezone handling |
| [docs/time-handling-phase3.md](docs/time-handling-phase3.md) | VTIMEZONE server comparison, selected zones-only roadmap scope, deferred matrix, and estimates; not implemented |
| [docs/roadmap.md](docs/roadmap.md) | high-level priorities |
| [deploy/](deploy) | systemd unit, example config and env file, Caddy and nginx configs |

## Quick start (development)

Needs Go 1.27.4+ and a MariaDB/MySQL database you can write to:

```sh
mysql -e "CREATE DATABASE whitegopher CHARACTER SET utf8mb4 COLLATE utf8mb4_bin"
export WHITEGOPHER_DB_DSN='root@tcp(127.0.0.1:3306)/whitegopher'
go run ./cmd/whitegopher useradd -admin -email me@example.com alice   # prompts for a password
go run ./cmd/whitegopher serve                                        # http://localhost:8080/admin/
```

For a real installation follow [docs/deployment.md](docs/deployment.md).

## Development

```
cmd/whitegopher/        CLI: serve, useradd, import, export, imip-receive, user management (list-users, set-password, set-admin, remove-totp, delete-user)
internal/server/        HTTP wiring, listeners, graceful shutdown
internal/buildinfo/     binary version string
internal/config/        YAML config and environment overrides
internal/store/         MySQL/MariaDB store, embedded migrations
internal/auth/          password hashing, Basic auth middleware
internal/netx/          trusted proxies, client address, login rate limiter
internal/obs/           access log and Prometheus metrics
internal/dav/           WebDAV/CalDAV/CardDAV handlers, REPORTs, sharing
internal/sched/         free-busy, iTIP scheduling, iMIP email
internal/index/         object validation and occurrence indexing
internal/admin/         web UI (templates and static assets embedded)
internal/importer/      import of the documented import format
internal/storetest/     throwaway test databases
deploy/                 deployment files
docs/                   documentation
```

Tests need a MySQL/MariaDB server where they may create and drop
`whitegopher_test_*` databases. Without it, database tests **fail** with an
explanatory message, so a green run always means they ran:

```sh
WHITEGOPHER_TEST_MYSQL_DSN='root@tcp(127.0.0.1:3306)/' go test -p 1 ./...
```

(`WHITEGOPHER_TEST_SKIP_DB=1` skips them on purpose; the pure unit tests in
`internal/index` and `internal/sched` need no database.) Use `-race` when
touching concurrency.

Tests are part of the change, not a follow-up: a bug fix must include a
regression test that would have caught the bug, and a new feature must include
tests covering its behavior.

CI additionally runs the black-box conformance suite
[caldavtest](https://github.com/Top-Ranger/caldavtest) against a live server
built from the change (see the `caldavtest` job in `.github/workflows/ci.yml`).
The build fails on any recorded `FAIL`. The full
`19d.26-time-range-component-matrix` profile is explicitly excluded and
documented in [the deferred phase-3 matrix proposal](docs/time-handling-phase3.md), while
`19d.8-floating-time-filter-timezone` must explicitly PASS. `SKIP`s are expected
and fine — they cover optional features whitegopher does not advertise (locking,
ACL, DeltaV, DASL, ...) and SHOULD-level behavior it deliberately does not
implement (arbitrary dead properties). The job creates three throwaway
users (alice, bob, charlie — the third enables the multi-sharee cases) with
`useradd -insecure-cheap-argon`, which hashes their passwords with the minimal
argon2id parameters (m=8, t=1, p=1): every request authenticates, and the
default cost would stretch the run past its timeout. `-insecure-cheap-argon`
prints a warning to stderr and is only for such disposable accounts, never for
real users.

The server stores everything in MySQL/MariaDB. MySQL 8 is tested — the suite
runs green on MySQL 8.0 — but MariaDB is the database we develop against and
support to the fullest.

## Dependencies and licenses

White Gopher is MIT. Direct dependencies are MIT/BSD/Apache-2.0 licensed except
`github.com/go-sql-driver/mysql`, which is MPL-2.0 (file-level copyleft: it
only affects modifications to that library's own files, not White Gopher).

Vendored timezone data includes CLDR Windows-zone mappings under Unicode-3.0
and Go's IANA `zoneinfo.zip` archive (IANA public-domain data with Go's
BSD-3-Clause tooling). See the notices in [docs/licenses/](docs/licenses/).
Generation is offline; `make check-generated` verifies that the committed
artifacts match their pinned sources.

## Logo

The logo is derived from the Go gopher, originally designed by
[Renée French](https://reneefrench.blogspot.com/) and licensed under
[CC BY 4.0](https://creativecommons.org/licenses/by/4.0/).
