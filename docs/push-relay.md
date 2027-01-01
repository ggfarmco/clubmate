# Push relay

`clubmate-push-relay` (`cmd/clubmate-push-relay`) is a small server that holds the APNs auth key. Each Mac's `remote` plugin sends its pushes to the relay with its own token; the relay signs them with the key and forwards them to APNs. No Mac holds the `.p8`. What gets pushed and when is decided on the Mac by the workspace's triggers that call `remote.push` (see [Remote § Real push](remote.md#real-push)); the relay only authenticates, validates and forwards.

The same server also serves the **tunnel routes** of the second Companion ↔ Mac path (`/v1/mac/…`, `/v1/d/…`, package `internal/tunnelrelay`): a Mac that uses the relay path holds a stream there with its push token, and its phones reach it through the relay when Tailscale does not. See [Tunnel relay](tunnel-relay.md).

The same server also takes **problem reports** from any Clubmate install (signed, anonymous or trusted by a Mac token), stores them on disk and hands them only to an admin token — see [Problem reports](#problem-reports).

It also takes **speed days** from the Macs whose user agreed to send them — see [Speed days](#speed-days).

## Configuration

Flags, each with an environment fallback:

| Flag | Env | Default | |
|---|---|---|---|
| `-listen` | `PUSH_RELAY_LISTEN` | `:8000` | address to listen on (plain HTTP) |
| `-key` | `PUSH_RELAY_KEY` | – | path to the `AuthKey_<KEYID>.p8` |
| `-key-id` | `PUSH_RELAY_KEY_ID` | `<KEYID>` of the file name | APNs key id |
| `-team-id` | `PUSH_RELAY_TEAM_ID` | – | Apple Developer team id |
| `-tokens` | `PUSH_RELAY_TOKENS` | – | Mac tokens file |
| `-admins` | `PUSH_RELAY_ADMINS` | – | admin tokens file for the reports API; unset → the private API answers `401` to everyone |
| `-bans` | `PUSH_RELAY_BANS` | – | banned report keys and IPs; unset or missing → no bans |
| `-reports` | `PUSH_RELAY_REPORTS` | `reports` | directory the reports are stored in (created `700`) |
| `-devices` | `PUSH_RELAY_DEVICES` | – | JSON file of the device tokens each Mac registered (see [Device binding](#device-binding)); unset → kept in memory only, lost on restart |
| `-signup` | `PUSH_RELAY_SIGNUP` | `on` | self sign-up of Macs at `POST /v1/macs` (see [Self sign-up](#self-sign-up)); `off` → that route answers `404`; `on` with no `-devices` → the relay does not start |
| `-tickets` | `PUSH_RELAY_TICKETS` | `tickets.json` next to `-devices` | JSON file of the tunnel's device tickets (see [Tunnel relay § Tickets](tunnel-relay.md#tickets)); unset and no `-devices` → kept in memory only, lost on restart |
| `-metrics` | `PUSH_RELAY_METRICS` | `metrics/` next to `-devices` | directory of the speed days (see [Speed days](#speed-days)); unset and no `-devices` → the routes answer `404` |
| `-metrics-quota` | – | `512` | most MiB of `-metrics` on disk |

APNs topic is fixed: `com.clubmate.companion`. JWTs (ES256) are reused for 50 minutes.

## Mac tokens

The tokens file has one line per Mac: `<name> <sha256 hex of the token>` (blank lines and `#` lines are skipped). A self-signed Mac (see [Self sign-up](#self-sign-up)) has two more fields: `k-<16 hex> <sha256 hex> key=<base64url public key> at=<unix time of the sign-up> [used=<unix time of the last use>]`. The relay re-reads the file when its modification time or size changes, so adding or revoking a Mac needs no restart.

The relay writes the file itself (a sign-up), to a temp file and renames it, under an exclusive `flock` on `<tokens>.lock`; `token add` and `token rm` take the same lock, so a sign-up and a `token add` at the same time lose no line. Keep the file in a directory the relay can write (the unit uses `~/push-relay/state/tokens`).

```
clubmate-push-relay token add <name> -tokens <file>   # prints a new cmr_… token once, appends its hash
clubmate-push-relay token rm <name> -tokens <file>    # removes the Mac's line
clubmate-push-relay token ls -tokens <file>           # lists names, a self-signed one with " (self)"
```

`token add` refuses a name that starts with `k-`: those are for self sign-up.

### Stats

```
clubmate-push-relay stats -tokens <file> [-devices <file>] [-metrics <dir>]
```

Reads the files and prints how many Macs use the relay; it changes nothing and needs no running relay. On the VM: `ssh <vm>.exe.xyz '~/push-relay/clubmate-push-relay stats -tokens ~/push-relay/state/tokens -devices ~/push-relay/state/devices.json'`.

| Line | Counts |
|---|---|
| `self-signed Macs N (live M)` | `k-` lines; live = not expired (see [Self sign-up](#self-sign-up)) |
| `hand-made tokens` | lines from `token add` |
| `live, never used` | live `k-` lines with no `used=` |
| `used in 1 / 7 / 30 days` | live `k-` lines whose `used=` is in that window |
| `(re)signed up in 7 / 30 days` | live `k-` lines whose `at=` is in that window; a sign-up again with the same key moves `at=`, so this is not a count of new installs (`signup k-… new` in the log is) |
| `devices N on M Macs` | device tokens of live and hand-made Macs, and how many of them have at least one |
| `speed days in 1 / 7 / 30 days A / B / C installs, N MiB` | installs with a stored speed day of that window, and the size on disk; `-metrics` defaults to `metrics/` next to `-devices`, and there is no line when the directory is not there |

A self-signed Mac is one install key, so one install, not one person; a Mac shows up only after its companion access was on. `used=` on disk is up to an hour behind the running relay, and so is "live": a Mac used in the last hour can show as expired when its `used=` on disk is over 90 days old, or missing with an `at=` over 7 days old. Expired lines are counted in `self-signed Macs` until the relay removes them (hourly).

The token itself is never stored on the relay; lose it and `token rm` + `token add` the Mac again.

## API

`POST /v1/push`, `Authorization: Bearer <mac token>`:

```json
{"token": "<hex device token>", "environment": "development", "type": "alert", "collapseID": "ntf_1", "payload": {"aps": {…}}}
```

- `401`: missing or unknown token (compared as sha256 hashes in constant time).
- `429`: more than 10 pushes a second per Mac (bursts up to 50).
- `403` `device token not registered for this Mac`: the Mac has registered its devices and this device token is not one of them (see [Device binding](#device-binding)). Logged as `push <mac name> <type> refused: device not registered`; APNs is not called.
- `400`: device token not hex or longer than 200 characters, `environment` not `development`/`production`, `type` not `alert`/`background`, `collapseID` longer than 64 bytes, `payload` not a JSON object or larger than 4096 bytes, or a body over 16 KiB.
- `200` `{"status": <APNs HTTP status>, "reason": "<APNs reason>"}` whenever APNs answered, also when it refused the push (e.g. `{"status": 410, "reason": "Unregistered"}`).
- `502`: APNs could not be reached.

`environment` picks `api.sandbox.push.apple.com` or `api.push.apple.com`; `apns-priority` comes from `type` (alert 10, background 5). `GET /healthz` → `200`.

Every push logs one line, `push <mac name> <type> <APNs status> <reason>`, never the payload.

The tunnel routes `/v1/mac/…` (Mac token, the same `cmr_` tokens) and `/v1/d/…` (device ticket) are in [Tunnel relay](tunnel-relay.md). Each tunnel request runs under its own `recover`, so a bug there answers `500` (or cuts that one response) and pushes go on.

`PUT /v1/devices`, `Authorization: Bearer <mac token>`, `{"tokens": ["<hex device token>", …]}`: replaces the set of device tokens this Mac may push to. At most 32 tokens, each hex and at most 200 characters (`400` otherwise); `401` and `429` as for a push (the same bucket); `500` when the file can't be written (the old set stays); `204` on success. Logs `devices <mac name> <count>`.

### Self sign-up

`POST /v1/macs` gives a Mac its own `cmr_` token with no step on the VM. The Mac signs the request like a problem report (`pkg/report.Sign` with the install's Ed25519 key: `X-Clubmate-Key`, `X-Clubmate-Time`, `X-Clubmate-Signature` over `method + path + time + sha256(body)`), no `Authorization`. The body is a JSON object of at most 1 KiB, today `{}`; unknown fields are ignored.

The Mac's name on the relay is `k-` + the first 16 hex of its public key. The body has no Mac name, user name or host name.

Checks, first failure answers (plain-text error; `429` has `Retry-After` in seconds):

| Check | Answer |
|---|---|
| `-signup off` | `404` |
| client IP banned | `403` |
| IP (IPv6 as its /64): 5 an hour and 20 a day, charged before the body is read | `429` |
| body over 1 KiB | `413` |
| missing or bad signature, time more than 5 min off | `401` |
| the same signature seen in the last 10 min | `401` |
| body not a JSON object | `400` |
| key banned | `403` |
| key: 3 an hour and 6 a day, a sign-up again included | `429` |
| the name has a line for another key | `409` |
| new key: 20 000 live self-signed entries in the tokens file | `503` `sign-up closed` |
| new key: all new keys together 50 an hour, a burst of 300 | `429` |
| device set or tokens file not written | `500` |

Success: `201` for a new name, `200` for the same key again, `{"token": "cmr_…", "name": "k-<16 hex>"}`. A sign-up again replaces the line of that key: the new token works at once and the old one stops (its next push gets `401`, its tunnel stream ends within one ping), and the Mac's device set stays; if the set is missing, the relay writes an empty one. For a new name the relay first writes an empty device set (see [Device binding](#device-binding)), then the token line. A self-signed Mac with no device set pushes to no device (`403`), so a lost devices file never opens the open mode for it.

A self-signed Mac has smaller tunnel quotas than a Mac with a token from `token add`: 512 MiB a UTC day, and all self-signed Macs together 200 GiB a UTC day; then only self-signed Macs get `429` (see [Tunnel relay § Quotas](tunnel-relay.md#quotas)). The tunnel lets in at most 32 Mac streams from one client IP, with the same client IP as the sign-up limit.

Expiry: a self-signed entry expires when it was not used within 7 days of its sign-up, or when it was not used for 90 days. A use is a push, a `PUT /v1/devices` or any tunnel `/v1/mac/…` call. The relay writes the time of the first use at once and later uses in one batch once an hour and at shutdown, as `used=` on the line. An expired token gets `401`, so a current Mac signs up again. The relay removes expired lines, their device sets and their tunnel tickets at each sign-up and once an hour (logs `expired <n> self-signed Macs`); only live entries count toward the 20 000 cap. A sign-up again starts the 7 days again; a sign-up with the key of an expired line that is not removed yet counts as new (`201`, a new-key slot, the cap, an empty device set). A new-key slot taken by a sign-up that then fails with `500` is given back. Lines without `key=` (`token add`) never expire.

Logs: `signup k-<16 hex> new|again <ip>`, `signup refused <status> <ip>`. Never the token.

A key ban (`key <hex prefix>` in the bans file) also takes the token away: push, `PUT /v1/devices` and the tunnel answer `401` for a self-signed Mac whose key is banned. A self-signed token does not make a problem report trusted: anyone can sign up, so the report stays anonymous (see [`POST /v1/reports`](#post-v1reports-public)).

`token rm k-<16 hex>` removes a self-signed Mac like any other; it can sign up again with the same key unless its key is banned.

### Device binding

Without it, any Mac token could push to any device token, and a phone that removed a Mac still got that Mac's pushes. Now:

- A Mac that has never called `PUT /v1/devices` (a Mac from before 10 Nov 2026) may push to any device token, as before. A self-signed Mac never has this open mode: its empty set is written at its first sign-up, and with no set at all (a lost devices file) it pushes to no device. Old Macs and old phones keep working until they update.
- Once a Mac has registered a set, even an empty one, a push to a device token outside it gets `403`. There is no way back to the open mode for that Mac name short of deleting its entry from the devices file.
- A current Mac sends its full set after a pair, a `pushToken` from a phone (an empty one when the phone removes that Mac, see [Remote § Real push](remote.md#real-push)), a revoke, and before a push when the set changed. A `403` makes it register again and retry once, so a relay that lost its file (or runs without `-devices`) catches up on the next push.
- The file stores the sha256 of each device token (lower-case hex), not the token, keyed by Mac name: `{"<mac name>": ["<sha256 hex>", …]}`, written to a temp file and renamed. `token rm` leaves the Mac's entry (the expiry of a self-signed Mac removes it); a Mac added again under the same name registers its set on its first push.

What it does not stop: the registration is authenticated by the Mac token alone. Whoever holds a Mac's relay token (a copied state dir) can register any device token for it and push there. Unpairing on the phone stops an honest Mac; against a leaked token the fix is still `token rm` on the relay. A phone-side proof (the phone, not the Mac, authorising each binding) is a backlog item.

## Problem reports

### `POST /v1/reports` (public)

The body is the report zip itself (`Content-Type: application/zip`, at most 25 MiB) with `report.json` at its root (`pkg/report.Meta`; `text` required, `text` and `summary` at most 20 KiB each). Every request is signed by the install's Ed25519 key (`pkg/report.Sign`): headers `X-Clubmate-Key`, `X-Clubmate-Time`, `X-Clubmate-Signature` over `method + path + time + sha256(body)`. An optional `Authorization: Bearer <mac token>` marks the report **trusted** with that Mac's name; an unknown or self-signed bearer is ignored and the report stays anonymous. A trusted report still needs a valid signature.

Checks, cheapest first; the first that fails answers:

| Check | Answer |
|---|---|
| client IP banned | `403` |
| IP limit (anonymous only): 10 an hour | `429` |
| no `Content-Length` (chunked) | `411` |
| `Content-Length` or body over 25 MiB | `413` |
| anonymous: an upload from the same client IP still in flight | `429` |
| 4 anonymous (or 2 trusted) uploads already in flight | `429` |
| missing signature headers, bad signature, time more than 5 min off | `401` |
| the same signature seen in the last 10 min (replay) | `401` |
| key banned | `403` |
| trusted Mac: 30 an hour; anonymous key: 3 an hour and 10 a day, all anonymous reports together 200 a day | `429` |
| `report.json` missing or invalid, or its fields over 64 KiB; an entry the dev Mac would refuse to unpack (`pkg/report.CheckEntries`: a name with a control character or invalid UTF-8, a path component over 255 bytes or a name over 1000 bytes, `../` or absolute, a first component `stored.json` or `.handled` in any case, not a regular file or folder, over 10 000 entries, an entry declared over 25 MiB, all declared over 100 MiB) | `400` |
| storage over the 2 GiB quota, or an anonymous report past the 1.5 GiB anonymous share | `507` |

A signature is recorded as seen only after the bans and limits have passed, so a report refused with `403`/`429` can be sent again with the same signature. The IP bucket (anonymous only) is charged before the body is read and stays charged when a later check refuses the request. The key and all-anonymous buckets are charged together only when all of them allow it, so a request refused by one takes no token from the others.

The body has a progressive read deadline: start + 10 s + bytes received so far / 64 KiB/s, never past start + 2 min. Whatever `Content-Length` it claimed, a sender is cut off as soon as the bytes it has sent fall below (elapsed − 10 s) × 64 KiB/s, so one that sends nothing is cut off after 10 s. The deadline is cleared once the whole body has arrived, so a keep-alive connection is left untouched afterwards. If the upload fails, the expired deadline stays in place and the reply carries `Connection: close`, so the server never waits on the rest of the body.

The 2 min cap applies to trusted Macs too: a full 25 MiB report needs about 213 KiB/s (~1.7 Mbit/s) of uplink, and a slower Mac has to send a smaller bundle. A cut-off upload gets `400` and frees its slot.

Success is `201 {"id": "rpt_…"}`; nothing else about stored reports ever goes back to a sender. Every report logs one line, `report <id> <mac name | sender <8 hex>> <bytes>`, never the content, the key or the IP.

A stored report cannot be matched to a relay account or an address. The client IP and the public key are used only in memory, for the bans and the limits. `sender` is an HMAC-SHA256 of the public key (first 8 hex) with a random secret that the relay makes at each start and never writes, so it only shows which reports came from one install since that start. The privacy page promises this ([privacy](privacy.md)), so nothing that names the install or its address may be added to `pkg/report.Stored` or to the log line.

The client IP is the last `X-Forwarded-For` hop when the connection comes from a loopback or private address (the exe.dev proxy), otherwise the connection's own address, so a client that talks to the relay directly can't pick its IP with a header. For the IP limit and the one-upload-per-IP rule, an IPv6 address counts as its /64; an IP ban matches its exact IPv4 address, the /64 of an IPv6 address, or a CIDR range. Trusted Macs skip the IP limit and the one-upload-per-IP rule: they authenticate with their token, are limited per Mac name (30 an hour) and have their own 2 upload slots.

Limits are token buckets; a bucket idle for 24 h is dropped. Each limiter and the seen-signature set hold at most 100 000 entries. When a limiter is full, a new key or IP drops the buckets that have refilled to their burst (at most once a minute) and gets `429` only if none had; a new signature past 100 000 gets `429` until old ones expire (10 min).

### Private API (admin token only)

`Authorization: Bearer <admin token>`; a Mac token, a signature or nothing → `401`.

- `GET /v1/reports?after=<id>` → `[]` of `pkg/report.Stored` (`id`, `received`, `trusted`, `mac`, `sender` (8 hex), `bytes`, `report` = `report.json`) with an id after `after`, oldest first, at most 100. Ids are given out in arrival order and always increase. They have the `pkg/report.NewID` format; a report that arrives in the same second as the last one, or after the clock went back, gets the last id's suffix + 1. So, while the relay runs, a report stored after a page can never get an id below that page's last id, and paging with `after=` doesn't skip it. After a restart, the relay continues from the newest id still on disk. If the newest reports were deleted before the restart and the clock has also gone back, a new id can sort below an older cursor.
- `GET /v1/reports/{id}/bundle` → the zip; `404` for an unknown id.
- `DELETE /v1/reports/{id}` → `204`, also when the report is already gone.

### Admin tokens

Same file format as the Mac tokens (`<name> <sha256 hex>`, re-read on change), a separate file:

```
clubmate-push-relay admin add <name> -admins <file>   # prints a new cmr_… token once
clubmate-push-relay admin rm <name> -admins <file>
clubmate-push-relay admin ls -admins <file>
```

An admin token works only on the private API; it can't push and a Mac token can't read reports. If the admins file is gone or doesn't parse, the private API answers `401` to everyone until it is fixed (`reload admins: …` in the log).

### Bans

The bans file is re-read when its modification time or size changes. One ban per line, `#` lines and blank lines skipped:

```
key cecc1507         # hex prefix of the public key (the `k-<16 hex>` of a sign-up) or the full key
ip 203.0.113.5       # exact client address (an IPv6 address bans its /64)
ip 2001:db8::/48     # a CIDR range
```

A line that doesn't parse keeps the previous bans in force and logs `reload bans: …`.

A report does not say which key or address to ban; the limits hold an install that sends too many.

### Storage

One directory per report, `<reports>/<id>/bundle.zip` + `meta.json`, both written to temp names and renamed. At start, an `rpt_…` directory without a valid `meta.json` is an interrupted write and is removed; nothing else in the directory is touched. The relay keeps only an index (id, time, size) in memory and reads `meta.json` from disk when listing. The total size on disk (`bundle.zip` plus `meta.json`) is capped at 2 GiB, of which anonymous reports may use at most 1.5 GiB, so the last 0.5 GiB stays free for trusted Macs: a report that would cross its class's cap gets `507` and pushes keep working. Reports nobody fetched are deleted 30 days after they arrived — checked on every report and once an hour.

## Speed days

A Mac whose user turned on "Send speed data" sends one document for each closed UTC day: histograms of how long app starts, screens and keys took ([Speed](metrics.md)). `pkg/metrics.Document` is the format.

### `PUT /v1/metrics/{kind}/{day}` (public)

No signature and no token. `kind` is `speed`; `day` is `YYYY-MM-DD`. The body is at most 512 KiB. The first check that fails answers:

| Check | Answer |
|---|---|
| client IP banned | `403` |
| unknown `kind` | `404` |
| `day` in the future or more than 31 days old (UTC) | `400` |
| 60 documents an hour from this IP | `429` |
| body over 512 KiB | `413` |
| body did not arrive in time | `408` |
| not the format: an unknown field, data after the document, a bad id, version, name, level or bucket, no rows or over 4000 | `400` |
| 10 new ids a day, or 16 MiB a day, from this IP | `429` |
| storage over `-metrics-quota` | `507` |

Success is `204`. The same id and day again replace the document, so a repeated send changes nothing. The relay does not check the list of names, since the app gets new names each night and the relay is deployed by hand.

A document is written again from its parsed fields, without its id, to `<metrics>/<kind>/<day>/<sha256 of the id>.json`. The id is in no file, reply or log line. The client IP is only in the limiters in memory. A file counts as whole 4 KiB blocks for the quota. The log line is `metrics <kind> <day> <bytes>`. The proxy in front of the relay sees the IP, as for each request.

A day is deleted 90 days after its date, in the hourly sweep. There is no way to delete one Mac's days sooner: only its id leads to them, and a Mac forgets the id when its user turns sharing off.

Anyone can send false documents with made-up ids. So these numbers are never the only reason for a decision or a notification.

### Reading them (admin token only)

- `GET /v1/metrics/{kind}` → `[{day, mark, installs}]`, oldest first; `mark` changes when a document of the day changes.
- `GET /v1/metrics/{kind}/{day}` → `[]` of `pkg/metrics.MacDocument`: `mac` (the file name, the same for one Mac on each day until its sharing goes off), `v`, `os`, `chip`, `rows`.

## Deploy on exe.dev

exe.dev VMs are x86_64 Ubuntu 24.04 with systemd. A new VM's HTTPS proxy `https://<vm>.exe.xyz` (Let's Encrypt `*.exe.xyz` certificate) forwards to port 8000 (`ssh exe.dev share port <vm> 8000` sets it), so the relay itself serves plain HTTP on `0.0.0.0:8000`. The proxy is private (exe.dev login) until `ssh exe.dev share set-public <vm>`; Macs need it public, the relay checks their tokens itself.

1. Create the VM: `ssh exe.dev new --name=<vm>`.
2. From the repo: `scripts/deploy-push-relay.sh <vm>.exe.xyz`. It cross-builds a static linux/amd64 binary, copies it to `~/push-relay/` with `deploy/push-relay/clubmate-push-relay.service` (its `REPLACE_ME_USER` set to the VM login), creates `~/push-relay/reports/` and `~/push-relay/state/` (mode 700), moves an old `~/push-relay/tokens` to `~/push-relay/state/tokens` once (the relay writes the tokens file, and the unit lets it write only in `reports/` and `state/`), creates empty `~/push-relay/state/tokens`, `~/push-relay/admins` and `~/push-relay/bans` (mode 600) and an empty tunnel tickets file `~/push-relay/state/tickets.json` (`{}`, mode 600) if missing, installs and enables the unit and restarts it once `~/push-relay/relay.env` exists. Run it again for every update; it never touches the key, `relay.env`, the tokens, the bans, the stored reports, the device bindings or the tickets file.
3. Copy the key and write `relay.env` without either passing through a terminal:

   ```bash
   ssh <vm>.exe.xyz 'umask 077 && cat > ~/push-relay/AuthKey_<KEYID>.p8' < ~/Downloads/AuthKey_<KEYID>.p8
   printf 'PUSH_RELAY_KEY=%s\nPUSH_RELAY_TEAM_ID=%s\n' "/home/<login>/push-relay/AuthKey_<KEYID>.p8" "<team id>" \
     | ssh <vm>.exe.xyz 'umask 077 && cat > ~/push-relay/relay.env'
   ssh <vm>.exe.xyz 'sudo systemctl restart clubmate-push-relay'
   ```

4. Check: `curl -fsS https://<vm>.exe.xyz/healthz`.

The unit sets `PUSH_RELAY_LISTEN=0.0.0.0:8000`, `PUSH_RELAY_TOKENS` (`~/push-relay/state/tokens`), `PUSH_RELAY_ADMINS`, `PUSH_RELAY_BANS`, `PUSH_RELAY_REPORTS`, `PUSH_RELAY_DEVICES` (`~/push-relay/state/devices.json`) and `PUSH_RELAY_TICKETS` (`~/push-relay/state/tickets.json`) to the files above, runs as the VM login with `NoNewPrivileges`, a read-only home except `~/push-relay/reports` and `~/push-relay/state` (`ReadWritePaths=`) and `Restart=always`.

An admin token for the dev Mac: `ssh <vm>.exe.xyz '~/push-relay/clubmate-push-relay admin add <name> -admins ~/push-relay/admins'`.

Logs: `ssh <vm>.exe.xyz 'journalctl -u clubmate-push-relay -f'`.

Locally, `make push-relay` builds `bin/clubmate-push-relay` and `make push-relay-linux` the linux/amd64 one.

## Adding a Mac

A Mac gets its token by [Self sign-up](#self-sign-up). Nothing to do for a current Mac: the remote plugin signs up by itself while companion access is on and the Mac has no relay set by hand (relay mode `auto`; [Remote § Relay for every Mac](remote.md#relay-for-every-mac)): it sends `POST /v1/macs` signed with its install key to the default address (`buildinfo.RelayURL`, `CLUBMATE_RELAY_URL` overrides it), stores the token, and signs up again with the same key after a `401`. It retries a refused or failed sign-up after 1 minute, ×2 up to 1 hour (a `429` waits its `Retry-After`) and stops on a `403`. A Mac with a hand-made token (`remote.set-push-relay url token`, mode `manual`) never signs up. By hand:

1. On the VM: `ssh <vm>.exe.xyz '~/push-relay/clubmate-push-relay token add <mac name> -tokens ~/push-relay/state/tokens'` prints `cmr_…`.
2. On the Mac: `clubmate command run remote.set-push-relay url=https://<vm>.exe.xyz token=cmr_…`; `remote.status` shows `push: true`.

## Revoking a Mac

`ssh <vm>.exe.xyz '~/push-relay/clubmate-push-relay token rm <mac name> -tokens ~/push-relay/state/tokens'`. A self-signed Mac can sign up again; to keep it out, ban its key (see [Bans](#bans)). Its next push gets `401`, and within one ping (25 s) the relay ends its tunnel stream and drops its channels; the Mac logs it and its phones fall back to the background refresh. On the Mac itself `remote.set-push-relay url=` clears the relay.
