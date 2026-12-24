# Board server

`clubmate-board-server` (`cmd/clubmate-board-server`, package `internal/boardserver`) is a small Linux program that keeps the Factory boards of a team. The owner's Mac stays the only engine of a board: it runs the agents and publishes what people may see. The server stores these records and files, knows who may read them, and tells the other Macs that something changed. It runs no agent and has no Factory code. In this version other people watch a board; they cannot act on it.

One program, one folder, one unit. The database is SQLite; nothing else is needed.

## What the server can read

The server and its administrator can read all that the board shows to people: titles, texts, threads, decisions, names of agents and people, and the documents attached to steps. They also see the name and the public key of each person's device.

The server never gets the code of a repo, transcripts of sessions, instructions or memory of agents. The working state of a board is on the owner's Mac. If that Mac is lost, cards and threads stay on the server, running work does not.

The database holds only hashes of device tokens and of link codes. The logs hold the method, the status, the time and the board id, never a text, a name, a token or a code.

## Install

You need a Linux machine, a name that points to it, and a proxy with a certificate (Caddy below; exe.dev and others work too).

1. Take `clubmate-board-server-linux-amd64` and its `.sha256` from the [release](https://github.com/ggfarmco/clubmate/releases) of the Clubmate that you use, check it with `shasum -a 256 -c clubmate-board-server-linux-amd64.sha256`, and copy it to `/tmp/clubmate-board-server` on the server. Or build it on a Mac:

   ```
   make board-server-linux
   scp bin/linux-amd64/clubmate-board-server boards.example.com:/tmp/
   ```

2. On the server, make the user and install the program and the unit (`deploy/board-server/clubmate-board-server.service`). Write your address in `BOARD_SERVER_URL` first.

   ```
   sudo useradd --system --home-dir /var/lib/clubmate-boards --shell /usr/sbin/nologin clubmate-boards
   sudo install -m 755 /tmp/clubmate-board-server /usr/local/bin/
   sudo install -m 644 clubmate-board-server.service /etc/systemd/system/
   sudo systemctl daemon-reload
   sudo systemctl enable --now clubmate-board-server
   ```

3. Put the proxy before it. `deploy/board-server/Caddyfile.example` is a whole Caddyfile. The proxy must not buffer `/v1/events`, must allow a request of 11 MB, and must add `X-Forwarded-For`.

4. Print the link for the first owner. It works once, for 24 hours. The owner pastes it in Clubmate: Factory › Open a team link….

   ```
   sudo -u clubmate-boards clubmate-board-server host-link -dir /var/lib/clubmate-boards -url https://boards.example.com
   ```

Run each command as the user of the unit. A command that runs as root can leave files that the server cannot open.

Each person who opens a host link may put their own boards on this server. The people of a board get their link from the owner of that board, in Clubmate.

## Configuration

Flags, each with an environment fallback:

| Flag | Env | Default | |
|---|---|---|---|
| `-dir` | `BOARD_SERVER_DIR` | – | folder of the database (`boards.db`) and the files (`blobs/`); made with mode `700` |
| `-url` | `BOARD_SERVER_URL` | – | address that goes into a host link, `https://<name>` |
| `-listen` | `BOARD_SERVER_LISTEN` | `127.0.0.1:8080` | address to listen on (`serve`) |
| `-behind-proxy` | `BOARD_SERVER_BEHIND_PROXY=1` | off | the address of a caller is the last one in `X-Forwarded-For`; use it only when a proxy is the only way in, else anybody can go around the limit of wrong links (`serve`) |
| `-tls-cert`, `-tls-key` | `BOARD_SERVER_TLS_CERT`, `BOARD_SERVER_TLS_KEY` | – | certificate and key, for a server with no proxy (`serve`) |

Clubmate connects by HTTPS only.

## Commands

| Command | Does |
|---|---|
| `serve` | runs the server |
| `host-link` | prints a link that lets one person put boards here; the server may run |
| `backup <file>` | writes one `.tar.gz` with the database and all files; the server may run; refuses a file that is already there |
| `restore <file>` | puts the state of a backup in place of the present one; the server may run |
| `boards` | lists the boards: id, state, owner, records, size, last contact of the owner's Mac |
| `delete <board>` | deletes one board with its records, files, people and links; cannot be undone |

## Backup

A timer that makes a backup each night and keeps 14:

```
# /etc/systemd/system/clubmate-boards-backup.service
[Service]
Type=oneshot
User=clubmate-boards
StateDirectory=clubmate-boards-backup
StateDirectoryMode=0700
UMask=0077
ExecStart=/bin/sh -c 'clubmate-board-server backup /var/lib/clubmate-boards-backup/$$(date +%%F-%%H%%M).tar.gz -dir /var/lib/clubmate-boards'
ExecStart=/usr/bin/find /var/lib/clubmate-boards-backup -name '*.tar.gz' -mtime +14 -delete

# /etc/systemd/system/clubmate-boards-backup.timer
[Timer]
OnCalendar=daily
Persistent=true

[Install]
WantedBy=timers.target
```

Copy the files to another machine. A backup holds everything that the server can read.

**Make a new backup after a Take over** (another Mac became the engine of a board). An older backup knows only the old Mac. After a restore of such a backup the server does not know the new Mac, and it needs a new host link.

## Restore

```
sudo -u clubmate-boards clubmate-board-server restore <file> -dir /var/lib/clubmate-boards
```

On a new machine, install the program first; the folder may be empty. If the present database is damaged, stop the server, move the folder away and restore into an empty one.

- A restored board is closed for people. It opens when the owner's Mac connects and sends its list of people. So a person who was removed after the backup does not come in again.
- All open links and all requests to join are cancelled. Make new ones.
- The owner's Mac sends what the backup does not have.
- A backup can hold a board that its owner took back later. No Mac connects for it, so it stays closed. `boards` shows it; remove it with `delete`.

## Update

Replace the program and restart the unit. The server changes its database at the start when that is needed; make a backup first, since an older program does not open a newer database. Most updates of Clubmate need no update of the server. When one does, Clubmate says "‹server› needs an update. Ask whoever runs it."

## Calls

All answers in JSON but `hello` (a plain `boardwire.Hello`) are `boardwire.Reply`: `result` or `error {code, message}`. The types, the codes and the limits are in `pkg/boardwire/rpc.go`. Each call but `hello` and the two pages needs the header `Clubmate-Protocol`; an older protocol than the server supports gets `too_old_client`.

| Call | Who | |
|---|---|---|
| `GET /v1/hello` | anybody | protocol and version |
| `GET /join`, `GET /host` | anybody | a page with no data; the code of the link stays in the browser |
| `POST /v1/join` | who has a link | makes a person and a device. A host link gives the right to make boards; an invitation makes a request that the owner confirms. With the token of a device on this server the request goes to that person |
| `POST /v1/rpc` | a device token | `{method, board, args}`; the right is checked on that board |
| `GET /v1/events` | a confirmed person | counters of the person's boards as server-sent events; the client then asks for `changes`. The same numbers can come again: the owner's Mac came on or went off |
| `GET`, `PUT /v1/blobs/<board>/<sha256>` | who may read the board; its engine | a file goes out only while a record of the board names it |

`internal/boardserver/rights.go` maps each method to its right; `TestEveryMethodForEveryCaller` compares it with a list for each kind of caller. A method that is not in the table is refused.

| State of a board | People | Engine |
|---|---|---|
| `hidden` | nothing | everything |
| `live` | read | everything |
| `returning` | read | everything but a new invitation |
| `retired` | only "taken back" and the time | the content is deleted, also from the free pages and the write-ahead log of the database (backups keep it); `board.create` makes a new one with no people |
| restored (beside the state) | nothing; `me` says `waiting` | `connect`, `people.sync`, `engine.take`; all else is `stale_storage` |

Limits: 1 MB a request, 8 MB a `publish`, 10 MB a file, 2 GB for one board, 4 MB of records in one answer of `changes`, 10 wrong links an hour for each address (IPv6: each /64). A file that loses its last record is deleted at once; an uploaded file that no record ever names is deleted after 24 hours. While a long read of the database is open, its write-ahead log cannot be emptied after a take back or `delete`: the server logs `the log of the database was not emptied` and tries again each hour. A full disk or a full board gives `server_full`, and the old state stays.
