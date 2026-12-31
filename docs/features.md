# Features and limits

What White Gopher does today, area by area, each with its known limits. Planned
work is in [roadmap.md](roadmap.md); options are in
[configuration.md](configuration.md).

> **Status:** everything below is covered by automated tests against MariaDB,
> but White Gopher has had **limited testing with real clients** (DAVx5,
> iOS/macOS Calendar and Contacts, Thunderbird, Evolution). Expect
> client-specific quirks until that has been done; see
> [client-testing.md](client-testing.md).

## Protocols and discovery

- WebDAV, CalDAV (RFC 4791) and CardDAV (RFC 6352): `PROPFIND` (Depth 0/1),
  `PROPPATCH`, `REPORT`, `MKCALENDAR`, extended `MKCOL`, `GET`/`HEAD`, `PUT`,
  `DELETE`, `COPY`/`MOVE`, `POST`, `OPTIONS`.
- Discovery: `/.well-known/caldav` and `/.well-known/carddav` redirect to
  `/dav/`; `current-user-principal`, `calendar-home-set`,
  `addressbook-home-set`.
- Tree layout: `/dav/principals/<user>/`, `/dav/calendars/<user>/<name>/`,
  `/dav/addressbooks/<user>/<name>/`. `/` redirects to the admin UI.

Limits: no `Depth: infinity` (an explicit one gets `403 propfind-finite-depth`; a
missing `Depth` header is treated as 0, not as RFC 4918's infinity, and any
other value than 0/1/infinity gets `400`; a `PROPFIND` body that does not
contain exactly one of `allprop`/`propname`/`prop` gets `400` (RFC 4918 §9.1);
only the properties listed here are stored. Arbitrary dead-property storage is
a SHOULD-level limitation (RFC 4918 §9.2), not a MUST: `PROPPATCH` refuses
unknown properties, and `MKCOL`/`MKCALENDAR` requests containing them fail
atomically; `CALDAV:calendar-timezone` is accepted only as an iCalendar object
with a single valid `VTIMEZONE` (RFC 4791 §5.2.2), and an
`MKCALENDAR`/extended-`MKCOL` whose `supported-calendar-component-set` names a
component the server does not honor fails as a whole instead of being
silently reinterpreted; collection names may not contain spaces; no WebDAV locking or ACL
methods are implemented (the `DAV` header advertises class 1 plus the
CalDAV/CardDAV, CalendarServer sharing, `sync-collection` and `quota` tokens,
not `3` or `access-control`); `PROPFIND` on `/` answers only the
current-user-principal and the DAV root; objects are limited by
`limits.max_request_mib` (10 MiB by default).

## Authentication

- HTTP Basic only (use TLS). Passwords are stored as argon2id. Digest is not
  supported. A legacy password hash from an import is kept only until that
  user's first login, which replaces it with argon2id.
- App passwords (*Account → App passwords*): random per-device credentials
  (`gdp-xxxxx-...`) that work for DAV in place of the account password, shown
  once, revocable one by one, with last-used time. They are stored as SHA-256
  (they are random, and it keeps every request cheap) and are not accepted for
  the admin UI.
- Optional two-factor sign-in for the admin UI (*Account → Two-factor*): TOTP
  (RFC 6238; any authenticator app) confirmed with a first code, eight one-time
  recovery codes, each code usable once, and a limit of five wrong codes per
  account per 15 minutes. While it is on, DAV accepts **only app passwords**
  (clients cannot answer a code prompt), so the account password cannot bypass
  it. An administrator can switch it off for a user who lost their device.
- Users only reach their own namespace (and collections shared with them).
- Failed logins, on DAV and in the admin UI, are logged (`login failed` with
  `user`, `ip` and `via`) and rate limited per client address (`login_limit`,
  default 10 per 15 minutes; `429` with `Retry-After`). The address is the
  rightmost `X-Forwarded-For` entry that is not a trusted proxy. IPv6 clients are grouped by /64.

Limits: the rate limit is in memory and per process. No LDAP/OIDC, no WebAuthn/passkeys, and no QR code for the TOTP key (enter it by hand or open the `otpauth://` link).

## Calendars and contacts

- Storage quotas: `limits.default_quota_mib`, overridable per user in the admin
  UI. A `PUT` that would exceed the owner's quota gets `507` with
  `DAV:quota-not-exceeded`; calendar and address book home sets report
  `quota-used-bytes` / `quota-available-bytes` (RFC 4331) when a quota applies.
  Shared collections count against their owner.
- Calendars (events, tasks, journals) and address books, with name,
  description, color, order and allowed component types.
- Ordinary owned flat collections support `COPY`/`MOVE` within the same user
  home and collection kind. `COPY` with `Depth: 0` copies only collection
  properties; absent `Depth` or `Depth: infinity` also copies members. `MOVE`
  accepts only `Depth: infinity` (including the default) and preserves
  collection identity, members, shares and public links. `COPY` does not clone shares, public links,
  notification settings or per-user variants. Special collections and shared
  mounts are refused.
- Objects: `PUT` requires a `Content-Type` matching the collection kind
  (`text/calendar` for calendars; `text/vcard` — or the legacy alias
  `text/x-vcard` — for address books), since without it the media type cannot be
  checked; anything else gets `403 supported-calendar-data` /
  `supported-address-data`, and so does an unsupported `version` parameter
  (anything but `2.0` for calendars, `2.1`/`3.0`/`4.0` for address books —
  RFC 4791 §5.3.2.1 / RFC 6352 §6.3.2.1 treat the parameter as part of the
  media type). A `charset` parameter other than `utf-8`/`us-ascii` (any
  case) gets `415`, since objects are stored and returned verbatim as
  UTF-8 and another declared charset cannot be honored (RFC 5545 §3.1.4/§6,
  RFC 9110 §15.5.16). Objects are validated on `PUT`
  (iCalendar 2.0 with the mandatory `PRODID`, vCard 2.1/3.0/4.0 with the
  mandatory `FN` and `UID`, one UID per object, allowed component
  types; UTF-8 required — RFC 5545 §3.1 / RFC 6350 §3.2 — with a leading BOM
  tolerated, otherwise `403 valid-calendar-data` / `valid-address-data`)
  with UID-conflict detection (`no-uid-conflict`), `If-Match` /
  `If-None-Match` and ETags. `If-Match` is
  compared strongly and checked atomically with the write (`412` on mismatch);
  `If-None-Match` uses weak comparison and also covers explicit ETag lists
  (`412` on match, not just `*`); on the public feed it is weak as well.
  Cards are served in their stored version: the response `Content-Type`
  carries `version=<stored>` and `address-data` elements carry a matching
  `version` attribute; a `GET` whose `Accept` or a report `address-data`
  element requests a different vCard version fails with
  `403 supported-address-data-conversion` (top-level for `GET`, per-href in
  reports) since no conversion between vCard versions is performed
  (RFC 6352 §5.1).
- Reports: `calendar-multiget`, `calendar-query` (component, property,
  parameter and text-match filters; time-range with recurrence expansion),
  `addressbook-multiget`, `addressbook-query` (`anyof`/`allof`, `contains`,
  `equals`, `starts-with`, `ends-with`), `sync-collection` (RFC 6578),
  `free-busy-query`. The `Depth` header is enforced where the RFCs require it:
  `sync-collection` only with `Depth: 0` (`400` otherwise, RFC 6578 3.6) and
  `addressbook-query` only with a `Depth` header of `0` or `1` (RFC 6352 8.6).
  `sync-collection` also requires exactly one `sync-level` element whose
  text is `1` or `infinite` (RFC 6578 6.1/6.3); anything else — including a
  missing or empty element — gets `400`. Collections are flat, so both
  levels report the same members.
  Invalid filter attributes — unknown `test`/`match-type`, malformed
  or inverted `time-range`, and constructs the RFC DTDs rule out
  (`is-not-defined` combined with `text-match`/`param-filter`, a
  `param-filter` with both of `is-not-defined`/`text-match`) — get `400`
  rather than being silently reinterpreted, and so does a
  REPORT body that is not well-formed XML; an unsupported
  collation gets `403 supported-collation` (RFC 4791 7.5, RFC 6352 8.3).
  An empty CardDAV `prop-filter`/`param-filter` is an existence test on
  the property/parameter (RFC 6352 10.5.1/10.5.2), and filter and
  selection names honor vCard group prefixes: a bare name matches
  properties in any group, a `group.name` name matches exactly that
  group (RFC 6352 10.5.1, 10.4.2). `i;ascii-casemap` folds US-ASCII
  letters only (RFC 4790 9.2); `i;unicode-casemap` prepares strings per
  RFC 5051 (titlecase mapping, then recursive decomposition). The
  default collation is `i;ascii-casemap` for CalDAV (RFC 4791 7.5) and
  `i;unicode-casemap` for CardDAV (RFC 6352 10.5.4). Collections
  advertise the supported collations (`i;ascii-casemap`,
  `i;unicode-casemap`, `i;octet`) via `supported-collation-set`.
- Partial `calendar-data` (`comp` / `prop` / `allprop` / `allcomp`,
  including `prop novalue="yes"`, which returns the property name and
  parameters with a trailing `:` and no value, RFC 4791 9.6.4; an empty
  `comp` returns the component with all its properties), `expand`
  (instances of a series within a window, in UTC, or as dates for all-day
  events; the moved instances of overrides at their new time) and
  `limit-recurrence-set`, in `calendar-query`, `calendar-multiget` and
  `sync-collection`. Malformed `expand`/`limit-recurrence-set` attributes
  (non-UTC, `end` not after `start`) get `400` (RFC 4791 9.6.5/9.6.6).
- Partial `address-data` in `addressbook-query`, `addressbook-multiget`
  and `sync-collection` (RFC 6352 10.4): `allprop` or `prop` selectors
  with `name` (group prefixes honored) and `novalue` narrow the returned
  vCard properties; without selectors the whole card is returned.
- `addressbook-query` honors `<limit><nresults>`: the first matches are sent
  and the collection gets `507` with `number-of-matches-within-limits`.
- Objects carry `Last-Modified` (and `DAV:getlastmodified`); a `GET` with
  `If-Modified-Since` and no `If-None-Match` can answer `304`, as can one
  whose `If-None-Match` (weak comparison, RFC 9110 §13.1.2) matches the
  current ETag. Deliberate: a compressing proxy (e.g. Caddy) appends
  `-gzip`, `-br` or `-zstd` to the `ETag` it hands out (Caddy inside the
  closing quote, `"abc-gzip"`, per RFC 9110 §8.8.3.3), so `If-None-Match`
  (also on `PUT`) ignores those suffixes — otherwise the client would echo
  back a validator the server never issued and conditionals would never
  match.
- Collections and objects both advertise their reports in
  `supported-report-set` (RFC 4791 §2, RFC 6352 §3).

Limits: the `timezone` element of a `calendar-query` is ignored, so floating
times are matched as UTC. Floating-time/`VTIMEZONE`-aware filtering is deferred
rather than adding a timezone-database runtime dependency; the current
`go-ical` blocker and possible future work are recorded in
[roadmap.md](roadmap.md); quotas count object data only, are checked just before a write (so
concurrent uploads can overshoot slightly) and do not stop scheduling from
delivering invitations into a full mailbox; a time-range query
matches a moved recurrence instance at its original time too (rare false
positive); times with non-IANA `TZID`s (e.g. Windows zone names) are treated as
unindexed, which keeps queries correct but slower;
only `text/calendar` and `text/vcard` are served (PUT additionally accepts the
legacy `text/x-vcard` alias, see above); if a series cannot be expanded
reliably when `expand` is requested (unknown `TZID`, more instances than the
internal cap), the object is returned unexpanded instead of failing the report
— a deliberate deviation from the MUST in RFC 4791 9.6.5;
arbitrary dead properties are not stored: a `PROPPATCH`, `MKCOL` or
`MKCALENDAR` that sets a property in an unknown namespace fails that property
and creates nothing for `MKCOL`/`MKCALENDAR`. This is a deliberate SHOULD-level
limitation (RFC 4918 §9.2): generic storage would require another schema and
namespace-aware XML storage/canonicalization path, increasing complexity and
security surface for an optional capability; the `expand-property` REPORT
(RFC 3253 3.8, required by RFC 4791 7.1) is not implemented.

## Scheduling (RFC 6638 / iTIP)

Advertised as `calendar-auto-schedule`; processing is server-side ("implicit").

- Every user has a scheduling **inbox** (`/dav/calendars/<user>/inbox/`, read
  only except for deleting items) and an **outbox** (`.../outbox/`, POST only,
  with `Content-Type: text/calendar` required on the POST).
  The names `inbox` and `outbox` are reserved. Every delivery is appended as a
  new inbox message (earlier messages are never overwritten); inbox items older
  than `scheduling.inbox_retention_days` (90) are pruned; clients are told
  through sync.
- Users are matched by account **email** (case-insensitive, unique) or
  principal URL; both appear in `calendar-user-address-set`.
- An organizer saving or deleting an event sends REQUEST or CANCEL to the
  attendees; an attendee changing their answer (or deleting the event) sends a
  REPLY, and an attendee adding an `EXDATE` declines that recurrence instance
  with a REPLY (RFC 6638 3.2.2.1). Local recipients get the iTIP message in
  their inbox **and** the event in their default calendar (chosen in the admin
  UI or with `schedule-default-calendar-URL`; the property is published only
  when explicitly set, and deleting the default calendar or setting the
  property to an invalid target fails with `default-calendar-needed` resp.
  `valid-schedule-default-calendar-URL`, RFC 6638 9.2). Replies update the
  organizer's copy, and delivery results are recorded as `SCHEDULE-STATUS`.
  A reply to a single instance of a recurring series creates the matching
  override in the organizer's copy. Attendees with
  `SCHEDULE-AGENT=CLIENT` are left to the client; the parameter must agree
  across all components of an object (RFC 6638 7.1) and is never included in
  delivered messages. `SCHEDULE-FORCE-SEND=REQUEST` (organizer) resp. `=REPLY`
  (attendee) forces a message for an otherwise insignificant change; unknown
  values are ignored and reported with status `2.3`, and the parameter is
  removed from the stored object after processing (RFC 6638 7.2).
- Attendees without an account get an iMIP email when `smtp` is configured;
  otherwise they are marked `3.7` (address not recognized, RFC 6638 3.2.9).
- `Schedule-Tag` (header and `CALDAV:schedule-tag` property) on scheduling
  objects, and `If-Schedule-Tag-Match` on `PUT`/`DELETE` (`412` on mismatch).
  The tag changes on **any** direct change to the object (RFC 6638 3.2.10) and
  whenever the server applies a REQUEST, CANCEL or REPLY to a copy.
  `Schedule-Reply: F` keeps an attendee's change or deletion from being sent
  to the organizer.
- Local attendees can also get a plain-text email (title, day and time,
  organizer, location; no attachment) when they are invited to a **new** event
  or an event is cancelled, deleted, or they are removed from it. This is for
  apps like DAVx5 that show no notification for invitations. It is a per-user
  setting on the account page (default on), needs `smtp` and an email address,
  and changes to events the user already has are never mailed.
- **Attendee privacy:** an organizer can hide the other attendees from their
  invitees (account page, *Attendee privacy*). Each invitee's REQUEST/CANCEL,
  inbox item, calendar copy and iMIP mail then list only the organizer and
  the invitee themselves, so nobody sees the others' email addresses; the
  organizer's own copy keeps everyone, and replies work as before.
  `scheduling.hide_attendees` is the default for organizers who have not
  chosen, `scheduling.force_hide_attendees` applies it to everyone (the
  checkbox is then locked). It affects invitations sent from now on, and it
  does not apply to events organized by an external sender.
- Attendees who are already invited are mailed again (iMIP) only after a
  significant change or when newly added; local attendees' copies are always
  updated, silently. Other edits (title, notes, alarms) do not resend.
- Inbound iMIP: `whitegopher imip-receive` reads one email (stdin or a file) and
  applies a REPLY from an external attendee to the local organizer's copy, or a
  REQUEST/CANCEL from an external organizer to local attendees. The calendar's
  ORGANIZER/ATTENDEE must equal the sender, the receiving mail server must have
  vouched for the sender (`Authentication-Results` with dkim, spf or dmarc pass;
  `scheduling.imip_require_auth`), and a message can never overwrite an event
  the user organizes or one from a different organizer. White Gopher does not
  fetch mail itself: your mail server pipes messages to it (see the deployment
  guide).
- Edits through a read-write share schedule **on the owner's behalf**:
  invitations, updates, cancellations and replies go out as the owner.
- Explicit scheduling: iTIP messages and free-busy requests POSTed to the outbox.

Limits: the `SCHEDULE-STATUS` codes follow my reading of the RFCs
and should be checked against real clients.

Known race: on `PUT`, the previous copy used to decide whether a change is
scheduling-significant (and so whether the Schedule-Tag changes) is read before
the write takes its lock. If another write to the same object lands in between
and the `PUT` carries no `If-Match`, that decision can be based on stale data
(a missed or extra re-invite, or a Schedule-Tag kept or reset wrongly). Clients
that send `If-Match` are not affected.

## Free-busy

- `free-busy-query` on a calendar or a single calendar object resource, and
  VFREEBUSY requests POSTed to the outbox (per-recipient `schedule-response`).
  Outbox free-busy REQUESTs are validated against the RFC 5546 3.3.2
  restrictions (single VFREEBUSY, required UID/DTSTAMP/DTSTART/DTEND/ORGANIZER,
  at least one ATTENDEE, no FREEBUSY/DURATION/REQUEST-STATUS/URL properties,
  UTC date-times); violations get `400 valid-scheduling-message`, an organizer
  that is not the poster gets `403 valid-organizer`.
- Busy time comes from all of a user's calendars that are not marked
  transparent (`schedule-calendar-transp`), with recurrences expanded, overrides
  and cancelled instances honored, `TRANSP` and `STATUS` respected, tentative
  time reported separately and declined invitations ignored.

By default **any authenticated user can query anyone's free-busy** (times
only, no details). A user can hide theirs under *Account → Privacy*; others then
get `3.8` (no authority) for that user, while the user can still query their
own. Limits: the setting is all-or-nothing (no per-person exceptions). Shared calendars do not count
towards the sharee's availability.

## Sharing

- A calendar or address book can be shared with other local users, read-only or
  read-write. By default shares are accepted automatically: the collection
  appears in the sharee's home set (named `<owner>-<name>` if the name is taken)
  and syncs like any other. Each sharee keeps their own name, color and order.
- With `sharing.require_accept` a new share is an **invitation** that waits for
  the sharee: in the admin UI (*Invitations* on the start page) or from the
  notification in a CalendarServer-style client. Declining keeps the collection
  out of their home; the owner sees "waiting" or "declined", and inviting again
  asks again. With `sharing.pending_expiry_days` an invitation nobody has
  answered for that long is withdrawn (the client is told) and the owner sees
  it as expired; inviting again asks again. `sharing.declined_retention_days`
  removes declined and expired shares after a while, and
  `sharing.notification_retention_days` (90) deletes old sharing notifications
  but never an open invitation.
- `current-user-privilege-set` reflects the access level. A sharee's view of a
  mounted collection carries the `shared` resourcetype marker and
  `CS:shared-url` pointing at the owner's collection. Deleting a mounted
  collection leaves the share; the owner deleting it removes it for everyone.
- Managed in the admin UI, or by clients through the CalendarServer sharing
  protocol: `CS:share` POST, the `CS:invite` and `CS:allowed-sharing-modes`
  properties, a **notification collection** per user
  (`/dav/calendars/<user>/notification/`, advertised as `CS:notification-URL`)
  holding `CS:invite-notification` resources for invitees and `CS:invite-reply`
  resources for owners, and `CS:invite-reply` POSTs to the home set to accept or
  decline. Notifications are dismissed with `DELETE` and syncable with
  `sync-collection`. The admin UI uses the same sharing service directly.
  `DAV` advertises `calendarserver-sharing`.

- **Public links**: the owner of a calendar or address book can turn on a
  read-only link (*Collection → Public link*) that works without a login:
  `/public/<token>.ics` serves the whole calendar as one iCalendar feed to
  subscribe to, `/public/<token>.vcf` an address book as one vCard file. The
  random token (125 bits) is the only credential; it can be replaced (the old
  address stops working) or turned off. The feed contains everything in the
  collection, attendees and notes included — the organizer's "hide attendees"
  setting applies only to scheduling messages, not to public links, so a
  public calendar feed discloses every attendee's address. The collection page
  warns about this before a link is created. Every wrong
  request — even a malformed token shape — counts towards the per-address
  rate limit. The rendered feed is cached in the database on access and
  invalidated by any change to the collection (name, color, objects); the
  cache is dropped when the link is turned off and is bounded in size with
  least-recently-used eviction.

Limits: the CalendarServer sharing protocol is **untested with real clients**;
no per-object permissions, public links are all-or-nothing (no "busy only"
view), no `DAV:sharees` / `DAV:invite` properties (a sharee's mount exposes
`CS:shared-url` instead, see above), and no administrator access level. The
incomplete draft `resource-sharing` endpoint is not advertised or implemented.

## Admin web UI (`/admin/`)

- First-run setup page, login with server-side sessions (24 h).
- Users manage their calendars, address books, shares, default calendar for
  invitations and their password, and download their own data export
  (*Account → Data export*, GDPR); administrators also create, edit, reset and
  delete users (the last administrator is protected).
- Optional footer links to a legal notice and a privacy policy page
  (`admin.legal_notice`, `admin.privacy_policy`).
- Password reset by email ("Forgot your password?" on the sign-in page) when
  `smtp` and `admin.base_url` are set: a one-hour, single-use link; the same
  answer whether or not the account exists; at most 10 requests per client
  address and 3 per account per hour. It ends all sessions, and two-factor, if
  on, stays on.
- Invite links (`admin.invites`: `admin` by default, `everyone` or `off`):
  single-use, 7-day links under **Invites** that let someone create their own
  account; bad-token attempts are rate limited per client address.
- Protections: HttpOnly SameSite=Lax cookies (Secure behind HTTPS), CSRF
  tokens, cross-origin POST rejection, strict content security policy, login
  rate limiting per client address (proxy-aware) and per username (the same
  answer whether or not the account exists), and a per-user cap on the emails
  scheduling sends (`scheduling.max_emails_per_hour`).

Limits: no audit log, no
administrator view of other users' collections, English only.

## Importing and exporting

`whitegopher import DIR|FILE.zip` loads users (optionally with legacy
password hashes), calendars, address books and objects from a directory tree
or a ZIP archive in the documented [data format](data-format.md), which
converters for other servers can produce. It is idempotent and has a
`-dry-run`. Sync tokens are not carried over, so clients do one full resync.
Shares and scheduling state are not part of the import format.

`whitegopher export USER [USER...]` writes a ZIP of the same tree format plus
an `export.json` per user with the account's settings, shares, app passwords
and public links, for GDPR data-export requests; secrets are blinded as
`"[blinded]"`. Several users can be exported into one ZIP, and the CLI-only
`-with-secrets` switch writes real credentials and tokens instead, so an
admin can move whole accounts to another server with
`whitegopher import transfer.zip`. See
[data format](data-format.md#behavior-of-the-export).

## Operations

- MySQL/MariaDB only; the schema is created and migrated automatically
  (forward-only). Pure Go: a static binary built with `CGO_ENABLED=0`.
- `GET /healthz` for monitoring, graceful shutdown on SIGTERM/SIGINT, logs on
  stderr (journald-friendly), as text or JSON.
- Optional structured access log (`log.access`) and Prometheus metrics on a
  separate listener (`metrics.listen`).
- `whitegopher version`; `make release` builds static archives for Linux
  (amd64/arm64/arm), macOS and FreeBSD with checksums.
- Trusted-proxy handling for `X-Forwarded-For` / `X-Forwarded-Proto`.

Limits: no built-in TLS (use a reverse proxy), no clustering guarantees beyond what the database gives
(several instances behind one database are covered by a test of concurrent writes through two instances; failed-login counts and metrics are per process, and only one instance should run during an upgrade).

## Deliberate divergences from the RFCs

Choices where White Gopher knowingly deviates from a strict or
CalendarServer-style reading of the RFCs (cross-checked against the
CalConnect caldavtester suite):

- **Lenient input, strict encoding.** A leading UTF-8 BOM is accepted when
  parsing iCalendar/vCard (RFC 5545/6350 do not allow it, but real clients
  send it), and non-UTF-8 content is rejected with `403 valid-calendar-data`
  / `valid-address-data` as RFC 5545 §3.1 and RFC 6350 §3.2 require.
- **Validation is permissive where the RFCs only say SHOULD.** Some objects
  Apple CalendarServer rejects with `403` (problem `EXDATE` combinations,
  duplicate alarms, …) are accepted; RFC 4791 §5.3.2 only requires rejecting
  unparseable or wrong-component data. The enforced MUSTs are: `PRODID`,
  `FN` and `UID` must be present (`403 valid-calendar-data` /
  `valid-address-data`), so a card without a `UID` is rejected on `PUT` — the
  importer still keeps such objects, importing them without index data.
  Structured vCard values follow the versioned ABNFs: a 3.0 card must carry an
  `N` property (RFC 2426 profile notes) with 1–5 components and `ADR` with
  1–7 components (`n-value = 0*4(text-value *("," text-value) ";") text-value`,
  `adr-value = 0*6(text-value ";") text-value`), while a 4.0 card fixes `N` at
  exactly five and `ADR` at exactly seven components (RFC 6350 §6.2.2/§6.3.1);
  violations get `403 valid-address-data`. Validation also covers text
  escaping, `BDAY`/`ANNIVERSARY`/`REV` temporal forms, `CLASS`/`KIND`/`GENDER`
  tokens, `LANGUAGE`/`TYPE`/`PREF`/`PID` parameters, vCard 4 logical
  cardinality, `CLIENTPIDMAP` references, and explicit URI/boolean/integer/
  float values. Unknown extension properties remain supported; this is not a
  validator for every possible IANA-registered extension. Scheduling messages
  posted to the outbox must likewise carry exactly one `PRODID` and one
  `VERSION:2.0` (RFC 5545 §3.7.3/§3.7.4).
- **`sync-collection` (RFC 6578) works on calendar/address book collections
  with `Depth: 0` only, not on home sets.** RFC 6578 §3.3 mandates `Depth: 0`;
  a `sync-level` other than `1` gets `400`, a missing one is treated as `1`
  (§3.3 also allows `infinity`, which we do not implement). `DAV:limit` in
  `sync-collection` is not supported (`sync-report-limit` is not advertised).
- **Floating times are matched as UTC** in time-range filters and `expand`
  (RFC 4791 §9.9 leaves the zone for floating times open; we chose UTC and
  ignore the query's `timezone` element).
- **No RFC 3744 ACL, no calendar-user-proxy, no server-to-server inbox.**
  The `DAV` header advertises class 1 + CalDAV/CardDAV only; ACL REPORTs get
  `403 supported-report`.
- **`getcontenttype` of calendar objects includes `component=VEVENT` etc.**
  (as in RFC 4791's own examples), not the bare `text/calendar`.
- **Implicit scheduling may rewrite a stored object** (to record delivery
  status), so a `GET` after a scheduling `PUT` can differ from the uploaded
  bytes (e.g. default `TRANSP:OPAQUE` may be omitted); the ETag is omitted
  on such responses for that reason.
- **`MKCALENDAR` on an existing collection returns `405`**, as RFC 4791
  §5.3.1 requires, not CalendarServer's `403`/`409`.
- **Quotas (RFC 4331) are reported only when a quota applies** (per-user via
  the admin UI or `limits.default_quota_mib`); with unlimited quota the
  `quota-used-bytes`/`quota-available-bytes` properties are absent rather
  than `0`/unbounded.
