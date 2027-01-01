# Data format: import and export

Version 1 · read by `whitegopher import DIR|FILE.zip`, produced by `whitegopher export USER [USER...]`

One plain directory tree serves both directions. The **import** format is
independent of any source server: to migrate from another CalDAV/CardDAV
server (or from files on disk), write a small converter that produces this
tree, then run the importer on it. White Gopher itself ships no converters;
ready-made ones live in
[whitegopher-contrib](https://github.com/Top-Ranger/whitegopher-contrib).

The importer takes either the plain directory or a ZIP archive holding that
directory tree inside (any `.zip` produced by `whitegopher export` works
directly).

The **export** format is the same tree inside a ZIP file, plus one metadata
file per user (`export.json`). It contains all data belonging to a user for
GDPR requests; secrets are blinded unless the CLI-only `-with-secrets`
switch is used (see [Export metadata](#export-metadata)). Because the export
uses this same tree, it is directly transferable: run `whitegopher import`
on the ZIP on the other server.

## Quick start

```sh
whitegopher import -dry-run ./tree       # validate, print counts and warnings, write nothing
whitegopher import ./tree                # import a directory tree
whitegopher import server1-export.zip    # import a ZIP archive directly

whitegopher export alice                    # write alice-export.zip
whitegopher export -o out.zip alice bob     # one ZIP with both users' trees
whitegopher export -o - alice               # write the ZIP to stdout
whitegopher export -with-secrets -o transfer.zip alice bob
    # CLI-only: write real credentials/tokens into export.json, for
    # moving accounts between servers; never use this for a GDPR export
```

An import run prints one line of counts and any warnings on stderr. Exit
status is non-zero on a fatal error (malformed manifest or JSON, a path that
is neither a directory nor a ZIP archive, database failure). An export run
prints one line of counts on stderr and fails on an unknown user or database
error. With several users and no `-o`, the output is `whitegopher-export.zip`.

## Layout

```
whitegopher-import.json                          manifest (required)
users/
  <user>/
    user.json                                    optional on import; written on export
    export.json                                  export only; applied to newly created users on import
    calendars/
      <slug>/
        collection.json                          optional
        objects/
          <uri>                                  one iCalendar file per object
    addressbooks/
      <slug>/
        collection.json                          optional
        objects/
          <uri>                                  one vCard file per object
```

Every `<user>`, `<slug>` and `<uri>` is a single path segment holding the
**percent-encoded** name (RFC 3986). The importer decodes it, so `a b.ics` is
stored as `a%20b.ics`; a literal `%` must be written `%25`. Names containing
`/` or NUL cannot be represented. Missing directories and files are treated
as empty. Anything else in the tree is ignored.

## Manifest: `whitegopher-import.json`

```json
{"format": "whitegopher-import", "version": 1, "generator": "my-converter 0.3"}
```

| Field | Required | Meaning |
|---|---|---|
| `format` | yes | Must be `"whitegopher-import"`. |
| `version` | yes | Must be `1`. A different number is refused. |
| `generator` | no | Free text naming the converter; not interpreted. Exports write `"whitegopher export"`. |

## `user.json`

| Field | Type | Meaning |
|---|---|---|
| `display_name` | string | Shown in the admin UI and used for scheduling. |
| `email` | string | Calendar-user address; stored lower-case. Needed for scheduling. |
| `digest_ha1` | string | Optional legacy password hash, `md5(user:realm:password)` as lower-case hex. It verifies the user's old password once, only if the server's `realm` equals the realm the hash was made with; the first successful login replaces it with argon2id. Omit it and set passwords in the admin UI instead. `user.json` exports never write it; `export.json` carries it blinded or with `-with-secrets`. |

The username is the directory name. Users are never made administrators by
an import. An existing user with that name is reused and **not** modified
(its `user.json` is ignored), so re-running never overwrites passwords.

## `collection.json`

All fields are optional.

| Field | Type | Applies to | Meaning |
|---|---|---|---|
| `display_name` | string | both | Name shown to clients. |
| `description` | string | both | Description. |
| `color` | string | calendars | e.g. `"#00ff00"`. |
| `sort_order` | integer | both | Clients sort ascending. Default 0. |
| `components` | string | calendars | Comma-separated component types the calendar accepts, e.g. `"VEVENT,VTODO"`. Default `"VEVENT,VTODO"`. |
| `timezone` | string | calendars | A `VTIMEZONE` component as text, the calendar's default time zone. |
| `transparent` | boolean | calendars | Leave the calendar out of free-busy. |
| `etags` | object | both | Map from object URI (decoded) to the ETag the source server served, so clients need not re-download unchanged objects. Surrounding quotes are stripped. Objects not listed get a content-derived ETag. Export-only in practice. |

Fields that do not apply to the collection kind are ignored. Existing
collections (same user, kind and slug) are reused and **not** modified.

The slug must match `[A-Za-z0-9_-][A-Za-z0-9._-]{0,127}` and must not be
`inbox`, `outbox` or the notification collection's name; collections with an
invalid or reserved slug are skipped with a warning. Rename them in the
converter.

## Objects

Each file in `objects/` is the complete body of one object, as a client would
`PUT` it:

- calendars: an iCalendar (RFC 5545) `VCALENDAR` with one UID, containing
  the event/task and any recurrence overrides;
- address books: a single vCard (RFC 6350 / RFC 2426 v3.0).

Requirements and behavior:

- **UTF-8 only.** A file that is not valid UTF-8 is skipped with a warning.
  A leading UTF-8 BOM is tolerated (and kept verbatim in the stored object).
  Converters must transcode legacy charsets and decode non-standard encodings
  (e.g. quoted-printable vCard 2.1) themselves.
- The importer stores bytes verbatim; it does not rewrite line endings.
  Exports write the stored bytes verbatim too.
- Files that fail iCalendar/vCard validation are still imported, without
  index data (no time-range or UID search), and a warning is printed. Fix them
  in the converter where possible.
- The object URI is the decoded file name (1–255 bytes, no `/`, not `.` or
  `..`). Keep source URIs if you want existing client configurations to keep
  working.
- Several objects may share a UID.

## Export metadata

`users/<user>/export.json` is written only by `whitegopher export`; the importer
reads it to restore an account (see
[Behavior of the importer](#behavior-of-the-importer)). It
carries the account data the tree format does not cover. By default secrets
are never written; the corresponding fields hold the literal string
`"[blinded]"` and are also listed in `blinded` so the omission is explicit.
Only `whitegopher export -with-secrets` (a CLI switch, never used by the
admin UI's GDPR download) writes the real values, so an admin can transfer
accounts between servers.

```json
{
  "format": "whitegopher-export",
  "version": 1,
  "exported_at": "2025-01-01T12:00:00Z",
  "user": {
    "username": "alice",
    "display_name": "Alice",
    "email": "alice@example.com",
    "is_admin": false,
    "default_calendar": "work",
    "quota_bytes": null,
    "hide_freebusy": false,
    "notify_invites": true,
    "hide_attendees": null,
    "totp_enabled": true,
    "totp_last_step": 0,
    "password_hash": "[blinded]",
    "digest_ha1": "[blinded]",
    "totp_secret": "[blinded]"
  },
  "shares_granted": [
    {"kind": "calendar", "slug": "work", "sharee": "bob", "access": "readwrite", "state": "accepted"}
  ],
  "shares_received": [
    {"kind": "calendar", "owner": "carol", "slug": "shared", "access": "read",
     "display_name": "Carol's calendar", "color": "#00ff00", "sort_order": 0,
     "transparent": false, "state": "accepted"}
  ],
  "app_passwords": [
    {"name": "phone", "created_at": "2025-01-01T12:00:00Z", "last_used_at": "2025-01-02T12:00:00Z", "token_hash": "[blinded]"}
  ],
  "public_links": [
    {"kind": "calendar", "slug": "work", "created_at": "2025-01-01T12:00:00Z", "token": "[blinded]"}
  ],
  "recovery_code_hashes": null,
  "sessions": null,
  "blinded": ["password_hash", "digest_ha1", "totp_secret", "recovery_code_hashes", "session_tokens", "app_password_token_hashes", "public_link_tokens"]
}
```

With `-with-secrets` the same fields hold the real values (password hash,
legacy digest, TOTP secret, recovery-code hashes, session token hashes with
CSRF and expiry, app-password token hashes, public-link tokens) and
`"blinded"` is empty.

| Field | Meaning |
|---|---|
| `user` | The account row and settings. `quota_bytes`/`hide_attendees` are `null` when unset. Credentials (`password_hash`, `digest_ha1`, `totp_secret`) are `"[blinded]"` unless the export ran with `-with-secrets`. |
| `shares_granted` | Collections the user shared with others, with the sharee's username, access level and state. Shares are personal data and therefore part of a GDPR export. |
| `shares_received` | Collections others shared with the user (the user's mount), with the owner's username and the user's own display settings for the mount. The shared objects themselves are **not** included: they belong to the other user. |
| `app_passwords` | Device credential names and timestamps; `token_hash` is `"[blinded]"` unless `-with-secrets`. |
| `public_links` | Public links the user created, per collection; `token` is `"[blinded]"` (it is a bearer credential) unless `-with-secrets`. |
| `recovery_code_hashes` | Hashes of the two-factor recovery codes; blinded unless `-with-secrets`. |
| `sessions` | Live login sessions (token hash, CSRF token, expiry); blinded unless `-with-secrets`. |
| `blinded` | Names of every secret category left out of the export; empty when `-with-secrets` was used. |

## Behavior of the importer

- **Input.** The path is either a directory containing the tree or a ZIP
  archive with the tree inside (as written by `whitegopher export`). A plain
  file that is not a ZIP archive is rejected. ZIP archives are limited to
  1 GiB of total decompressed data by default; use
  `import -max-decompressed-mib N` to choose a different positive limit.
- **Idempotent.** Existing users and collections are reused; objects are
  overwritten by URI. Repeat runs are safe.
- **Not atomic.** An error stops the run; objects imported so far remain.
  Re-run after fixing the cause.
- **`-dry-run`** parses and validates everything (including the iCalendar
  and vCard checks, and `export.json`) and writes nothing. Counts are of
  what a real first run would create; in a dry run every user directory
  counts as a user.
- **`export.json` is applied to newly created users only.** When present,
  its account settings and — if they were written with `-with-secrets` —
  its credentials (password hash, legacy digest, TOTP secret, recovery-code
  hashes, sessions, app-password token hashes, public-link tokens) are
  restored, so an export ZIP can be imported on another server as-is.
  Blinded secrets are skipped with a warning. An existing user with that
  name is reused and **not** modified, so re-running never overwrites
  passwords. Users are never made administrators by an import.
- Sync tokens are not part of the format; clients do one full resync after a
  migration.
- Sharing and scheduling inboxes are not part of version 1: `shares_granted`
  and `shares_received` in `export.json` are recorded in the export but not
  re-created on import.

## Behavior of the export

- **Scope.** The export contains all data belonging to the user: their
  account row and settings, their own calendars and address books with all
  objects, shares they granted and received, app passwords and public links.
  It excludes data where the user merely appears in another user's calendar
  (e.g. as an attendee of an event): those objects belong to the other user
  and are not part of this export.
- **Secrets are blinded.** Password hashes, the legacy digest, the TOTP
  secret, recovery-code hashes, session tokens, app-password token hashes and
  public-link tokens are replaced by `"[blinded]"` and listed in `blinded`.
- **Cached public feeds are not included.** The server caches a rendered copy
  of each public link's feed (`/public/<token>.ics|.vcf`) to serve it fast.
  That cache is derived data: a re-serialization of objects that are already
  in this export, so it carries no additional personal data and is left out.
  It is also deleted when the public link is turned off or the collection is
  deleted.
- **Container.** The tree is packed into a single ZIP file
  (`<user>-export.zip` by default for one user, `whitegopher-export.zip` for
  several, `-o FILE`, or stdout with `-o -`). The CLI takes several users at
  once (`whitegopher export -o transfer.zip alice bob`), producing one ZIP
  with one `users/<name>/` tree each; the admin UI offers the same download
  for the signed-in user only, at Account → Data export
  (`GET /admin/account/export`). Unzip it to inspect or re-import the tree.
- **Secrets.** Blinded by default, including in the admin UI download. Only
  the CLI switch `whitegopher export -with-secrets` writes the real
  credentials and tokens into `export.json` (and leaves `blinded` empty),
  for server-to-server transfers. Handle such a ZIP like a password list.
- **Transferable.** An export is a valid version 1 import tree: run
  `whitegopher import transfer.zip` on the other server. Without
  `-with-secrets`, calendar/address-book data and non-secret account settings
  carry over; credentials, app-password tokens, public-link tokens, sessions,
  and two-factor secrets/recovery codes do not. Those secret values are
  restored only from a `-with-secrets` export, and only for users that do not
  exist yet. Sharing is not re-created.

## Writing a converter

1. Create the root directory and `whitegopher-import.json`.
2. For each user, create `users/<name>/user.json`.
3. For each collection, write `collection.json` and one file per object under
   `objects/`, percent-encoding names.
4. Run `import -dry-run`, fix warnings, then import for real.

Minimal complete example:

```
tree/whitegopher-import.json
tree/users/alice/user.json
tree/users/alice/calendars/work/collection.json
tree/users/alice/calendars/work/objects/standup.ics
tree/users/alice/addressbooks/main/objects/bob.vcf
```

A converter should be a standalone program or script, in any language, that
reads the source system and writes this tree; it needs no White Gopher code.
Changes to the format bump `version`; version 1 files remain readable by
later releases.
