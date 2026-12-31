# Roadmap

Ordered by what I would do next. See [features.md](features.md) for what
exists and for the limits that motivate these items.

## Next: prove it with real clients

First passes with DAVx5 and Kontact (Akonadi) are recorded in the results table
of [client-testing.md](client-testing.md), and the server sees limited
real-world use with DAVx5, Thunderbird and Kontact. Before adding more
features, complete the runs that are still empty there — iOS/macOS Calendar
and Contacts, Thunderbird and Evolution: account setup via `.well-known`,
create/edit/delete, sync after offline edits, invitations (accept/decline),
sharing, free-busy. The checklist, test data and seed script are in
[client-testing.md](client-testing.md). Fix whatever surfaces. This is the biggest open risk (scheduling and Apple
sharing especially), and the results decide the order of everything below.

## Maybe sometime later

### Floating-time and `VTIMEZONE`-aware filtering

Maybe sometime later, blocker is https://github.com/emersion/go-ical/issues/10

The query `timezone` element is currently ignored and floating times are
matched as UTC. Implementing the deferred `19d.8` and `19d.26` behavior needs
reliable timezone parsing and recurrence evaluation without giving up the
static-binary deployment model or adding an unbounded runtime timezone
service.

## Not planned

- Generic arbitrary dead-property storage: RFC 4918 §9.2 makes it a SHOULD,
  and the additional schema plus namespace-aware XML storage and
  canonicalization would add complexity and security surface for an optional
  capability.
- SQLite or Postgres as the server's database.
- Built-in TLS or ACME: use a reverse proxy.
- A Docker image (deployment is a static binary plus MariaDB).
