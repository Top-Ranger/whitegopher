# Roadmap

Ordered by what I would do next. See [features.md](features.md) for what
exists and for the limits that motivate these items.

## Next: prove it with real clients

Before adding more features, complete repeatable runs for DAVx5, iOS/macOS
Calendar and Contacts, Thunderbird, Kontact and Evolution: account setup via
`.well-known`, create/edit/delete, sync after offline edits, invitations
(accept/decline), sharing and free-busy. Use the checklist, test data and seed
script in [client-testing.md](client-testing.md), record exact client/OS
versions, and link the results to issues or other evidence. Fix whatever
surfaces. This is the biggest open risk (scheduling and Apple sharing
especially), and the results decide the order of everything below.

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
