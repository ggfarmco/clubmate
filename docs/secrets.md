# Secrets

The `secrets` plugin stores tokens, passwords and keys on this Mac. Agents use them by name; a value does not go into a reply, a card, a log line or an error text.

## What it protects

It keeps values out of agent transcripts: an agent that is not hostile cannot print or read a value by accident. It does not stop an agent that tries. Such an agent can:

- read an item of the Keychain with `security`, since Clubmate writes it with that tool;
- call an internal command of the plugin itself;
- start a process below a command that got a value;
- type into a terminal the user opened;
- change a value so that the mask does not know it.

## Store

A secret has a name (upper case letters, digits and `_`, 2 to 64 characters), a kind, the workspaces it works in, a note, a policy and the fields of its kind.

| Kind | What it is |
|---|---|
| `http` | an API token that Clubmate adds to each request, see § HTTP proxy. `http` holds the base URL, where the value goes and the allowed methods and paths. It has an `env` name only when the user gives one; then a program can get it too. |
| `env` | a value that a program reads from its environment. `env` is the name of the variable (default: the name of the secret), `programs` the programs that may get it. |
| `ssh` | a private ssh key without a passphrase, with the `hosts` it may sign in to (at least one). |
| `file` | the content of a file, such as a `.p8` key or a service account. `env` is the variable that gets the path of the copy. |
| `signer` | a private key that signs inside Clubmate, see § Signing keys. It has an `algorithm`, a `publicKey`, for secp256k1 and Ed25519 an `address`, and no env, programs, hosts, policy or mask setting. |
| `reference` | a name that macOS holds, such as a code-signing identity or a `notarytool` profile. It has no value, no env and no policy; it only names the target in the record of a run. |

- **Values** are in the login Keychain, service `Clubmate secrets`. A dev build uses `Clubmate secrets (dev)`, so builds do not share items. A test app (`CLUBMATE_TEST_MODE=1`) and Go tests use files in the plugin's state dir, never the Keychain.
- One value is one or more items: the base64 text is cut into parts of 2,400 characters, since `security -i` fails for a longer line. The account of an item is `<name>@<generation>#<part>`.
- A new value gets a new generation. The plugin first stores which generation it writes, then the parts, then the metadata that names it, and then removes the old one. A save that fails or a crash in the middle keeps the old value, and the leftover items are removed at the next start.
- **Metadata** (all other fields) is in plugin storage.
- A value has at most 64 KiB. A longer one is refused, never cut. An `env` value with a NUL byte is refused; a `file` keeps each byte.
- A value under 8 characters is `short`: transcripts do not mask it. The list marks it, unless Mask is off for it.
- The name and the kind do not change. For another name, add a new secret and delete the old one.
- **Where it works**: all workspaces, or a list with at least one. An empty list is refused, so a forgotten field does not open a secret to all. A deleted workspace stays in the list for the same reason.

## Settings page

Settings › Secrets is where the user adds, changes and deletes secrets (drawn by the plugin). An action from an agent session, another plugin or another device is refused.

Each page has an address, and what is picked, filtered or typed is on the client, so two windows do not share it:

| Route | Shows |
|---|---|
| `secrets.settings {tab, secret, session, decision, limit, note}` | the list, or the audit with its filters |
| `secrets.edit {name}`, `{request}`, `{env}`, or none of them | one secret; a new one for the request of an agent, from the environment, or empty |
| `secrets.import {file}` | the `.env` file: without `file`, the choice of one |
| `secrets.rules {name}`, `secrets.profile {profile}`, `secrets.record {record}` | the rules of a key, a profile, one audit record |
| `secrets.audit.list {tab, limit}`, `secrets.audit.record {record}` | the audit on the phone and the iPad, read-only |

A press names its secret, profile or job, and a save brings the whole form. A save of an edit, of rules or of an import also brings `seen`, the mark of what the form was drawn from: when the thing changed since then, the save is refused as `stale` and nothing changes. The mark comes from times, names and sizes, never from a value. `save` of `secrets.edit` is `secret` ([Typed secrets](sdui-protocol.md#typed-secrets)): the client keeps the value in memory only and the core does not write it down. Clubmate also has no value, and no hash of one, in a tree, in the storage or in a log.

- **Secrets:** each secret with its kind, programs, workspaces, policy and last use. ↩ or a click opens Edit; the row menu has Edit, Show in Audit and Delete.
- **Needs you** and **Jobs with a grant** are about [jobs that run by themselves](#jobs-that-run-by-themselves).
- **Add and Edit** save like `secrets.set`: ⌘↩ saves, ⎋ cancels. The value field only writes. After a save the page shows "set" and the date, and Replace; no page holds a value or its length. A failed save keeps the sheet open with the reason and the name of the field; the value must be pasted again.
- **SSH key and File** come from a file: drop it or type its path. The plugin copies the content; the file stays where it is. A key with a passphrase is refused.
- **Name only** (kind `reference`) offers the code-signing identities and the `notarytool` profiles of this Mac. The plugin reads their names with `security find-identity` and `security dump-keychain` without `-d`, which gives no value and asks nothing.
- **Signing key:** Make a new key, or Import a private key in hex, a PEM file or a recovery phrase. After Add the page shows the address and the public key, each with Copy, and Export key.
- **Found in the environment** lists the well-known names (`GH_TOKEN`, `GITHUB_TOKEN`, `ASC_KEY_ID`, `ASC_KEY_PATH`, `CLOUDFLARE_API_TOKEN`, `LINEAR_API_KEY`) that Clubmate was started with and that are not stored. Import opens the Add sheet, for an env value or an API token; the plugin reads the value at the save, and the page never holds it. An imported name is dropped from the agents' environment, see below.
- **Import .env** makes secrets and a profile from a `.env` file, and **.env profiles** lists them; a click shows the variables, the command to copy and Delete profile. The secrets of a deleted profile stay. See [.env profiles](#env-profiles).
- **Audit:** the records with filters for the secret, the session and the decision, 50 at a time (at most 1,000; Export has all). A click shows one record. Export writes what the filters show. Keep sets how many days the log stays: 30, 90 or 365; older files go at the next daily clean-up.

## Commands

- `secrets_list` (agents and the user) → `[{name, kind, note?, policy, scope?, env?, programs?, hosts?, target?, noMask?, hookMayAllow?, http?, proxy?, algorithm?, publicKey?, address?, rules?, short, created, updated}]`. An agent sees only the secrets of its workspace.
- `secrets_run {secrets | profile, command, cwd?, timeout?}` (agents) → `{exit, output, truncated?, replaced?}`; `cm secrets run --secret NAME -- program` does the same in a shell. See [Run broker](#run-broker) and [.env profiles](#env-profiles).
- `secrets_sign {key, format, payload}` (agents) → `{signature, publicKey, address?, txHash?, signed?, auditId}`; `cm secrets sign --key NAME --format FORMAT < payload.json` does the same in a shell, see § Signing.
- `secrets_request {name, kind, why}` (agents) → `{exists, offered, note?}` asks the user for a secret that is not stored. The user gets an offer card (see `docs/agents.md` § Offer cards); its key opens the Add sheet with the name, the kind and the agent's reason. The reply does not wait for the user. The same request again within 10 minutes makes no second card.
- `secrets.set {name, kind, value, allWorkspaces | scope, …}` (user only) adds a secret or changes the fields that are given. `valueBytes` (base64) in place of `value` brings bytes that are not text.
- `clubmate secrets set NAME [--kind ‹kind›] [--all-workspaces | --workspace ‹id›…]` adds a secret or changes its value, also on a server with no app. It asks for the value with no echo, or reads it from stdin; the value is never an argument and is not printed. A `file` keeps each byte of the input, also the last line end, and its file name. The other kinds are text: one line end at the end is cut, and data that is not UTF-8 is refused before anything changes. A new secret needs `--kind` and a scope. The limit is 64 KiB. A call from an agent session is refused.
- `secrets.delete {name}` (user only) deletes the secret and its value.

- `secrets.import-env {path, lines, profile?, file?, noMask?, policy?, keepFile?, gitignore?}` (user only) → `{profile, repo, file, vars, stays?, deleted?, note?}` makes a profile from a `.env` file; the sheet **Import .env** calls the same code. See [.env profiles](#env-profiles).
- `secrets.export-key {name, path}` (user only) writes the private key of a signing key to a new file, after a confirmation on the Mac.

User only means: a call from an agent session, from another plugin or from the phone is refused.

**The ElevenLabs key.** In a release build the plugin copies the key of Settings › Voice (Keychain item `Clubmate voice key`) to the secret `ELEVENLABS_API_KEY` once; the old item stays. The voice plugin is the only plugin that reads a value to use it (`secrets.fetch`, this name only, each read in the audit log); the agents plugin gets the values only to mask them (§ Where it applies). The voice plugin may set and delete this one secret, since its Settings page has the field.

`secrets.changed {values}` goes out at start and after each change; `values` is how many stored values can be masked. The other events are in § Hooks.

## Callers

A process that uses a secret shows whose it is with a signed token in `CLUBMATE_SECRETS_CALLER`. The plugin signs it (HMAC-SHA256 with a key it makes at its first start); the token holds the kind, the id, the agent session and the workspace, no time and no secret.

| Process | Token |
|---|---|
| an agent session | that session |
| a terminal the user opened | that terminal |
| a terminal an agent opened | the agent session, also after a restart of the terminal; none when the agent's session is not known |
| the script of `git_test` | that run, with the session that asked; a run that a job or a plugin started with no session is a [job](#jobs-that-run-by-themselves), never the user |

- A token works only while its caller is open: a closed session, an exited terminal or an ended test run is refused. The plugin keeps the lists of open callers in memory and follows the bus; for a caller it does not know it asks once, for at most 3 s, and no answer is a refusal with "try again".
- A token stays good over a restart of the plugin and of Clubmate. An open `git_test` run is dropped when git says that it does not go on.
- A session, a terminal and a plugin never inherit the token of the terminal that Clubmate was started from.
- A process that starts while the plugin gives no answer (2 s) has no token, so it cannot use a secret until it starts again. A running Codex session gets the token at its next turn.

## Policy and grants

A secret has a policy, which says when Clubmate asks the user:

| Policy | When it asks |
|---|---|
| `session` (default) | once for each session: the answer is a grant that also covers the sessions below it |
| `each` | at each use |
| `auto` | never |

A terminal of the user is never asked: the user typed the command. A `reference` has no policy.

- **The card** is a permission card in the session that asks (see `docs/agents.md` § Cards of the secrets plugin). It shows the secret and the command line, with each stored value as `‹NAME›`, at most 1,000 characters, then the file of the program and the folder.
- **Allow for this session** makes a grant for that session and that secret. A session below uses it without a card, and its audit record says whose grant it was. A session above does not get it.
- **Allow once** is for the command on the card only, with the same program file in the same folder. Another command of the same session gets its own card.
- **Deny** ends the calls that wait on the card. A run that needs several secrets opens a card for each one, and Deny on one takes back its other open cards, unless another call waits for them, also when the run has stopped waiting before the answer. An Allow once that the user gave to the same command before ends too.
- Uses of one secret in one session that come at the same time share one card.
- A call waits up to 100 s. Then it is refused with "asked the user in Clubmate; run it again after the answer", and the card stays. A later answer is kept for the next call, also over a restart of the plugin.
- A session of a job that runs by itself has nobody to ask, see below.
- A grant is stored. It goes to the session that a handoff makes, and it ends when its session closes, when the secret is deleted, or at the next start when the session is gone. When the agents plugin does not answer, no grant is dropped.

### Jobs that run by themselves

A session of a cron job, a trigger, a graph run or a night run, and each session below it, never waits for an answer. It gets a secret with the policy `auto`, or one with a standing grant for its job; else the use is refused at once.

A cron job or a trigger can also run `git_test` with no session. Its script is under the same rule. Clubmate does not know which job it was, so its grant ("Allow for test runs of jobs") covers all such runs in that workspace.

- **A refusal** makes one row in Settings › Secrets under Needs you ("Nightly release could not use GH_TOKEN") and one entry in the Needs you list of the workspace, which opens that page (`agents.needs-set`, see `docs/agents.md` § Needs you). A second refusal of the same job and secret adds nothing. A job without a name (a night run, a test run) shows with its workspace: "A test run of a job in shop". Allow for this job makes the grant. Dismiss takes the row and the entry away until the next refusal.
- **A standing grant** is for one job and one secret. It covers each use, also with the policy `each`, and stays until the user removes it under Jobs with a grant or deletes the secret. It follows the job: a job that is edited later keeps it.
- **Allow a job** makes a grant before the first refusal. It lists the cron jobs and triggers that start an agent session (`agents.new`) and the graphs. A graph, a night run and a test run of a job count only in their workspace, since two workspaces can have a graph with the same name.
- Grants (`standing/<job>/<secret>`) and refusals (`refused/<job>/<secret>`) are stored. The plugin sends the list again at its start and on `agents.ready`. Each grant change is in the audit log.

## Names dropped from agent sessions

When a secret is stored, the name of its variable (`env`) goes out of the environment of agent sessions, so an agent asks for the secret and does not find it by accident. A plain setting of a `.env` profile with Mask off stays. A name that is not stored stays, also a well-known one. The agents plugin asks for the names with the hidden command `secrets.env-names` (only that plugin may call it) at start and at each `secrets.changed`, and keeps the last list for a start when no answer comes.

- **Claude** keeps `AWS_*`, `ANTHROPIC_AUTH_TOKEN` and `CLAUDE_CODE_OAUTH_TOKEN`, since it can sign in with them. The page says so at such a secret.
- **Claude** has one process for each worktree, and a session of it cannot remove a name of that process. So each session gets a hook that removes the names in the agent's shell. A session that has the hook also drops a new name at its next command.
- **Codex** starts zsh with the user's profile, which can set a name again. So its `ZDOTDIR` is a folder of Clubmate with files that read the user's own files first and then remove the names. The user's own `ZDOTDIR` works as before.

**Limits.**

- Hooks and MCP servers of a Claude process that runs already have the old environment until it ends.
- A session that started when no name was stored gets the hook or the folder at its next start.
- A Codex user whose shell is bash gets a name back when the bash profile sets it.
- A value that the agent can read in a file, such as `~/.zshrc`, is not hidden. Remove it from the file after the import.
- The words and labels of a [session's result](agents.md#session-result) are masked as every text of the log is. The pixels of its screenshots are not: a value that a picture shows stays readable in it.

## HTTP proxy

The plugin listens on `127.0.0.1`. An agent sends the request there, and the plugin adds the token and forwards it over TLS. So the agent never holds the token.

```
curl "$CLUBMATE_SECRETS_URL/c/$CLUBMATE_SECRETS_CALLER/GH_TOKEN/repos/o/r/pulls?state=open"
```

`secrets_list` shows this form as `proxy`. A tool that takes only a base URL can use it, since the caller is a part of the path. What stands after the name goes behind the base URL.

1. The plugin checks the caller, the workspace, the method and the path, and then the policy. A question to the user holds the request for up to 100 s. The card shows method, host and path, and says when there is also a query, more headers than the usual ones or a body, but not their text. An answer that comes after the 100 s counts for the same request only, also the same headers and body; with a body over 1 MiB or a streamed one the agent is asked again.
2. A refusal is 403 with `{"error": "…", "from": "clubmate"}`; a service that does not answer is 502 in the same form.
3. The reply goes back as it comes, also server-sent events, with the token masked in the headers and the body. The status and the time go into the audit record.

- **The rule** (`http` in `secrets_list`): `base` starts with `https://`. The value goes into `header` with `template` (default `Authorization` and `Bearer {value}`), or into the parameter `query`. `methods` and `paths` limit the requests; empty allows all. A path is a prefix below the base URL that ends at a `/`: `/repos/example` allows `/repos/example/app`, not `/repos/example2`. It is compared with its upper and lower case.
- **Path forms.** The path is decoded once, and `..`, `.` and `//` are resolved before the check. An encoded slash or backslash, a double encoding, `..;` and control characters are refused. So a GitLab project needs its number, not `group%2Fproject`.
- **Not sent on:** `Authorization`, `Cookie`, `Proxy-*` and `Referer` of the agent, and headers that change the method or the path after the check (`X-HTTP-Method-Override`, `X-Original-URL` and others). A service that reads the method from the body (`_method`) can still go around a limit on methods.
- **Not sent back:** `Set-Cookie`, trailers and `Content-Length`.
- **Redirects** go to the caller and are not followed. A client that follows one leaves the proxy, so it has no token there.
- **Compressed replies** are refused with 502, since they cannot be masked. The proxy asks for an uncompressed one. WebSocket and other upgrades are refused.
- **The port** is stored and taken again at each start, so open sessions keep a working URL. When another program has it, the plugin takes a new one; then a session that is open needs a restart. Until then its caller token goes to the program that has the port now; the token names the session and holds no value, and the program would have to run on this Mac.

## Run broker

`cm secrets run --secret NAME [--secret NAME…] [--timeout 5m] -- program args…` runs one program with the secrets in its environment. Agents can also call `secrets_run`, which starts the same command.

1. It checks that the program exists, then asks the plugin. The plugin checks the caller, the workspace, the program and the policy, and writes the audit record.
2. The values go to the process of `cm` and to the program, nowhere else. They are not in an argument.
3. stdout and stderr go through the mask. The exit code is the one of the program: 124 after the timeout, 126 when it cannot be run, 127 when it is not found, 128 + n after signal n, 2 when the shell has no caller.
4. At the end, the exit code and the time go into the audit record, also when the plugin restarted in the middle.

**Programs.** With `programs` set, a secret goes only to those. A name (`gh`) is the program that the PATH finds; `./gh` or `/tmp/gh` needs its own path in the list. Without it, these are refused, because their arguments can print the value: `sh`, `bash`, `zsh`, `fish`, `dash`, `ksh`, `csh`, `tcsh`, `env`, `xargs`, `sudo`, `doas`, `su`, and `python`, `node`, `bun`, `ruby`, `perl`, `osascript` with code on the command line or from stdin, or with an option before the script that the check does not know. The check also reads the name of the file behind a link. A script file is allowed. A refusal comes before a value is read. This stops an accident; a program that gets a value can still pass it on.

**SSH keys.** The program gets `SSH_AUTH_SOCK` of an ssh-agent that holds only this key and ends with the run; the key is not in its environment.

- Only `ssh`, `scp`, `rsync` and `git` (`clone`, `fetch`, `ls-remote`, `pull`, `push`) from the PATH or `/usr/bin` can use it, and each host that the command names must be in the list. For git, the first name after the options must be a remote that goes over ssh, or (not for `push`) an address; the plugin asks git where it leads, so `insteadOf` rules count.
- Only common options work; each other option is refused, since it can send the key to another host or run a local command: `-A`, `-F`, `-S`, `-I`, `-o ProxyCommand`, `git -c`, `--recurse-submodules` and more (lists in `plugins/secrets/sshoptions.go`). The remote shell of rsync must be `ssh` with plain options and no quotes.
- The run drops the `GIT_*` and `RSYNC_*` variables of the shell, sets `GIT_SSH_COMMAND` and `RSYNC_RSH` to `/usr/bin/ssh` and turns submodule recursion off, so the settings of the repository cannot change the ssh command.
- The hosts are compared as the command writes them, so an alias of `~/.ssh/config` needs its own entry, and what that file sets for the host still counts. The hooks of the repository run with the key too, and `sftp` is left out, since its commands can start a local shell.

**Files.** The program gets the path of a copy (0600) in a private folder of the temp dir (0700). The copy goes away when the run ends. The plugin stores the path of the folder before it is made, and removes the folder of a run that was killed at its next run or start. A program that goes on in the background loses the file at the end of the run.

**`secrets_run` only:**

- It runs in the worktree of the session with the environment of the session: the names that agents never get are dropped, each stored `env` name too (but not a plain setting of a profile with Mask off), and the values of the land gate are set, so a `git push` in it meets the same hooks. When Clubmate cannot read that environment, nothing runs.
- Clubmate counts the program as a process of the agent, so it cannot run a command that is only for the user. When Clubmate cannot mark it, it does not start.
- `output` holds at most 64 KiB, the first and the last half. The program is stopped after `timeout` (1 to 600 s, default 120).
- The user's Bash rules and the resource slots do not see it. A heavy build uses `cm secrets run` in the shell.

**Limits.** The program writes to a pipe, not to a terminal, so it may print without colours or ask no questions. In an interactive terminal it stays in the process group of `cm`, so it can read the keyboard and ⌃C reaches it.

## .env profiles

A profile is a set of stored secrets for one repo, for example `dev` or `test`: the name of each variable, the secret behind it, and the name of the file it came from. All worktrees of the repo share it, so a new worktree needs no copy of the `.env`.

**Import.** Settings › Secrets › **Import .env** offers the `.env` files of your workspaces, or takes a path. It shows the name of each line and what happens to it, never a value.

- Each ticked line becomes one secret with the policy **per session** that works in all workspaces. Plain settings (a number of up to 5 digits, `true`, a word such as `development`, a URL with no password) come with the mask off; you can change it for each line.
- A name that a stored secret has already, with another value, is saved as `NAME_DEV` (the name of the profile). With the same value, policy and mask, the stored secret is used, so an import that stopped in the middle can go on. An import never changes a stored secret.
- A line that tools read in different ways stays in the file and cannot be ticked: a `$` before the end of the value, a `#` in a value with no quotes, a quote that does not end, text after the closing quote, a `\` in double quotes other than `\n` and `\r`, a name that is there twice, an empty value. The sheet says why.
- Clubmate saves each value, reads it back and compares it. Only then the imported lines leave the file; all other bytes stay as they are, also behind a link. When nothing is left but blank lines, the file is deleted. When the file changed in the meantime, nothing is written and the sheet reads it again.
- The history of git keeps old values. When the file was ever committed, replace the values at their providers.

**Run.** `cm secrets run --profile dev -- npm run dev`, or `secrets_run` with `profile`, puts all values in the environment of the program. You get one card for the whole profile, and a grant for each secret of it. A profile with a secret that was deleted does not run.

**`--dotenv`** (only in a shell) also gives the program the file, for tools that read it themselves.

- The file is a FIFO in the working folder: a program gets the text only when all programs that have it open are below the run. `cat .env` in the agent's own shell prints nothing. When Clubmate cannot list the readers, nobody gets the text, and the run says so once on stderr and names `--dotenv=file`.
- `--dotenv=file` writes a real file (mode 0600) for the time of the run. Use it when a tool needs a regular file: bash `. ./.env` reads nothing from a FIFO. **An agent can read this file while the run lives**, and the card says so.
- A file that exists is never replaced: the run is refused. At the end of the run the file goes away; after a crash the plugin removes it at its next run or start, and only the file that the run made.
- A value that no line of a `.env` can hold in one meaning is refused by name before the start. It still works with no `--dotenv`.
- Clubmate looks at the readers before and after each write, a few milliseconds apart. A program outside the run that came in between is a `leak` record with its name, and a notification.

**Limits.**

- With lines left in the `.env`, `--dotenv` is refused in that folder. In another folder, such as a new worktree, it works.
- Two readers at the same time, one of them outside the run, both get nothing. A program that leaves the run (a daemon) gets nothing.
- Clubmate cannot see a reader of another user, such as root. Then it serves nobody.
- After `kill -9` of `cm` the FIFO stays until the plugin's next run or start, and a program that reads it waits.
- Some tools (Next.js, Vite) replace `$NAME` inside a value again, but the value in the environment wins.

## Signing keys

A `signer` is a private key that never leaves the plugin: no program, request, plugin or transcript gets it. An agent sees its name, algorithm, public key and address in `secrets_list`.

| Algorithm | For | Address |
|---|---|---|
| `secp256k1` | EVM, Hyperliquid, Bitcoin | EVM, with the EIP-55 capitals |
| `ed25519` | Solana, Aptos, Sui, ssh | Solana |
| `p256`, `p384` | JWT | none |
| `rsa` | JWT | none |

- **A new key** comes from the random source of macOS. A new RSA key has 3072 bits. **Import** reads 64 hex digits (Ed25519 also 128: seed and public key; P-384 96; RSA none), a PEM file (PKCS #8, PKCS #1, SEC 1 or OpenSSH, no passphrase; RSA with 2048 to 8192 bits) or a BIP-39 recovery phrase in English with its passphrase and path (BIP-32 for secp256k1, SLIP-0010 for Ed25519, where each number needs `'`). Only the key made from the phrase is stored. An error names the place of a wrong word, never the word.
- **Store.** The Keychain item (same service as the other values) can be read only by this plugin of a build with the same signing identity: not by another app or another plugin of Clubmate. `security` gets the value only when the user allows it in the dialog that macOS then shows. An update of Clubmate keeps the access. macOS shows no dialog for it: a build that has no access gets an error.
- **A build with no signing identity** (ad hoc) refuses to add a key, since the next build could not read it: "signing keys need a signed build". A dev build is bound to the name in its Apple Development certificate, so a new certificate can lose its dev keys.
- **Another program can write** to the item. So each load compares the key with the public key in the metadata, and a key that differs is refused.
- **A key is not replaced.** Add a new secret instead. Delete removes the key: without a copy you lose what its address holds.
- **Export key** writes a new file that only the user can read: secp256k1 as hex, the others as PEM. The Mac asks first, and the audit log has a record with the path. No page and no reply shows the key.

## Signing

`secrets_sign` decodes the payload, shows the user what it does and signs only the bytes that the decoder built. The payload is always JSON text.

| Format | Payload | What is signed |
|---|---|---|
| `evm-tx` | the fields of `eth_signTransaction`, or the unsigned bytes as `"0x…"` | type 2 (EIP-1559) and type 0 with a chain id (EIP-155). The reply has `signed`, the transaction to send. |
| `eip191` | `"text"`, or `{"raw": "0x…"}` for bytes | a personal message |
| `eip712` | `{types, primaryType, domain, message}` | typed data. A field that no type names is not signed; the card says so. |
| `hyperliquid-action` | `{action, nonce, testnet, vaultAddress?, expiresAfter?}` | the hash of an action of the exchange. The order of the keys is part of it, so send the same action to the exchange. |
| `solana-tx` | the message (not the whole transaction) in base64 | legacy and version 0 messages that ask for a signature of this key |
| `psbt` | a PSBT of version 0 (BIP-174) in base64 | the inputs of this key: legacy, SegWit v0 and the Taproot key path, also in a multisig script that names the key. The reply has `signed`, the PSBT with the signatures, not finalised; `signature` lists them with commas. |
| `jws` | `{header, payload}`, or the text `header.payload` in base64url | a JWS with `alg` ES256, ES384, RS256, PS256 or EdDSA, as the key has it. The reply has `signed`, the whole token. |
| `digest` | `"0x…"`, 32 bytes | a raw hash. Refused, unless the rules let an agent ask; then each one is a card |

- **Inside the rules** of the key (§ Signer rules) a signature goes out at once. **Outside them it is a card** with Allow once and Deny. Line 1 is the whole decision (`Base · 0.2 ETH → 0x…`), then the reason (`Why it asks: over the limit of 100 USDC for one signature`) and the decoded content. An answer is good for one signature of that payload, also after a restart.
- **Nobody there:** a session of a cron job, a trigger or a graph run, and a terminal of the user, sign only inside the rules. A standing grant does not change this.
- **Token calls** are decoded: ERC-20 `transfer`, `transferFrom`, `approve` and `increaseAllowance`, and the typed data of Permit (EIP-2612, DAI) and Permit2. The card names USDC, USDT, DAI and WETH by their contract on the known chains; each other token shows as `250000000 units of token 0x…`, never with the symbol that it gives itself. Each other method is not decoded, and the card says so.
- **Refused:** EVM types 1, 3 and 4, and a transaction with no chain id, since it is valid on every chain; bytes that are not exactly one transaction or message; an address with a wrong checksum; a key that shows twice in the JSON; a fraction in a Hyperliquid action (prices and sizes are texts); a Hyperliquid action that the user signs as typed data (`usdSend`, `withdraw3`, `approveAgent` and others): send it as `eip712`; a PSBT input with another sighash type than ALL (Taproot: the default), or one without SegWit and without its previous transaction; `alg` `none` or of another key; the JWS headers `crit` and `b64`; content that is too long for the card, since the user must see all of it.
- **Signature:** `0x` and r, s, v with v 27 or 28; Ed25519 on Solana in base58; `jws` in base64url. `txHash` is the id of the transaction; on Solana only when this key pays the fee, on Bitcoin only when this key signs all inputs and each has native SegWit, since another input can still change the id.
- **Hyperliquid:** an order counts price × size in USDC, rounded up; a trigger order counts the higher of its price and its trigger price; a modify counts as a new order; a cancel counts nothing. The card names an asset by its number, and by its name when the rules of the key hold that coin.
  A sell fills at its price or higher, so the card says "or more" (see the limit in § Signer rules).
- **Bitcoin:** each output is a payment, but not one that goes back to an address that only this key can spend. Change to a multisig or to a Taproot output with a script tree shows as a payment, since another key may spend it. When the amount of an input is not proven by its previous transaction, the card says that the fee can be higher. A PSBT does not name its network, so the card shows `bc1…`, `1…` and `3…` addresses also for a test network.
- **JWT:** the card lists the claims and the header, with the times as dates, and says when the token never expires.
- **Network fee:** the card shows the most it can be: gas limit × `maxFeePerGas` (or `gasPrice`) on EVM; on Solana 5,000 lamports for each signature and the compute-unit price × limit (1,400,000 units when the message sets none). The L1 data fee of an L2 is not in the transaction, so it is not in this number.
- **Agent text** on the card (messages, names, texts in typed data) stands in “ ”, with new lines and control characters escaped.
- Clubmate signs, it does not send. The audit record holds the format, the decoded content, the payload hash, the signature and the transaction hash. Of a JWT it holds only the SHA-256 of the signature, since the claims and the signature together are a token.
- The vectors in `plugins/secrets/sign/testdata` name their source: the EIPs, BIP-174, BIP-340, BIP-341, RFC 7515, RFC 8037, the Hyperliquid Python SDK, eth-account, solders, embit and PyJWT. The SDK has no vector with `expiresAfter`, so that one was made with it.

### JSON-RPC signer

A `secp256k1` key has an address for viem, ethers and other tools that take an RPC address as the signer: `proxy` in `secrets_list`.

```
$CLUBMATE_SECRETS_URL/c/$CLUBMATE_SECRETS_CALLER/sign/HL_BOT
```

- **Methods:** `eth_accounts`, `eth_chainId`, `eth_signTransaction` (the reply is the signed transaction as one text), `eth_signTypedData_v4` and `personal_sign` (the message as `0x…`). Each signature goes the same way as `secrets_sign`: the rules, the card, the hooks and the audit log. A list of up to 100 requests is answered one after the other.
- **It does not send.** `eth_sendTransaction` and each other method are refused with the code 4200. Read the nonce and the fees from your own RPC address, sign here, then send the result there with `eth_sendRawTransaction`.
- **`eth_chainId`** is the chain of the rules when they name exactly one. Else put the number at the end of the address: `…/sign/HL_BOT/8453`. The chain that is signed is the one in the transaction.
- **A refusal** is the JSON-RPC error 4001 with the reason. A card can take up to 100 s, so set a timeout of 120 s and no retries. When the client stops waiting, the card stays; after the answer send the same request again.

```js
// viem
import { createPublicClient, createWalletClient, http, parseEther } from "viem"
import { base } from "viem/chains"

const { CLUBMATE_SECRETS_URL: at, CLUBMATE_SECRETS_CALLER: caller } = process.env
const chain = createPublicClient({ chain: base, transport: http("https://your-rpc.example") })
const signer = createWalletClient({
  chain: base,
  transport: http(`${at}/c/${caller}/sign/HL_BOT`, { timeout: 120_000, retryCount: 0 }),
})
const [account] = await signer.getAddresses()
const fees = await chain.estimateFeesPerGas()
const nonce = await chain.getTransactionCount({ address: account })
const serializedTransaction = await signer.signTransaction({ account, to, value: parseEther("0.001"), nonce, gas: 21_000n, ...fees })
await chain.sendRawTransaction({ serializedTransaction })
```

```js
// ethers
import { JsonRpcProvider, parseEther } from "ethers"

const { CLUBMATE_SECRETS_URL: at, CLUBMATE_SECRETS_CALLER: caller } = process.env
const chain = new JsonRpcProvider("https://your-rpc.example")
const signer = await new JsonRpcProvider(`${at}/c/${caller}/sign/HL_BOT`).getSigner()
const { maxFeePerGas, maxPriorityFeePerGas } = await chain.getFeeData()
const nonce = await chain.getTransactionCount(signer.address)
const signed = await signer.signTransaction({ type: 2, chainId: 8453, to, value: parseEther("0.001"), nonce, gasLimit: 21_000, maxFeePerGas, maxPriorityFeePerGas })
await chain.broadcastTransaction(signed)
```

`signMessage` and `signTypedData` of both work the same way. `sendTransaction` does not, since it asks the signer to send.

## Signer rules

Settings › Secrets › the key › Rules opens a page for the user. No agent and no command can change it. A new key has no rules, so each signature asks.

| Row | What it limits |
|---|---|
| What it may sign | the formats. A personal message, a JWT and typed data that moves no known token always ask, so they have no box. **Raw hash** lets an agent ask; each one is a card. |
| Actions | Hyperliquid: `order`, `modify`, `batchModify`, `cancel`, `cancelByCloid`, `scheduleCancel`. Each other action always asks. |
| Coins | Hyperliquid assets. Write a name (`ETH`, `HYPE/USDC`), a number, or `testnet:ETH`. |
| Chains, Methods | EVM chain numbers; `transfer`, `approve` and so on. A plain coin transfer has no method, so Methods does not check it. |
| Domains, Primary types | the name of the EIP-712 domain and the main type |
| Recipients | full addresses of accounts and contracts: who gets a token, who may spend it, the vault or subaccount of a Hyperliquid action, the token account on Solana. A Bitcoin address of a test network counts as its script. |
| Limits | for each asset: the most for one signature and for one day (UTC) |
| Per minute | the most signatures in a minute. Empty means no limit. |

- **In a list `*` means any, and an empty list asks.** An asset with no limit, or with only one of its two limits, asks. An unlimited approval always asks.
- **The network fee counts** with the value, as the most that can be paid. So a token transfer also needs a limit for the coin of its chain ("no limit for ETH, the network fee"), and the day count can be higher than the real cost.
- **What counts for a day:** each signature that Clubmate gives, also one that you allowed on a card. The count is stored before the signature goes out, and given back when signing fails. When it cannot be stored, there is no signature.
- **Assets:** one limit holds for the same symbol on all chains and on Hyperliquid. A token that Clubmate does not know is written with its contract address and counted in its smallest units.
- **Coins are numbers.** When you save, Clubmate asks `api.hyperliquid.xyz` (public data, `meta` and `spotMeta`) for the number of a new coin and keeps the name of that moment. Signing itself needs no network. A spot pair signs at once only when its quote is USDC; a builder perp always asks.
- **Limit:** an order counts price × size. A buy cannot cost more, but a sell fills at its price or higher, so a sell with a low price counts less than it is worth. The limits do not bound the value of a sell. An order with the price 0 or the size 0, and one on the whole position (`positionTpsl`), always asks.
- A job that was refused shows under Needs you with the button Rules.

## Hooks

The [Hooks](hooks.md) screen has five events for secrets, in the group Clubmate.

| Event | When | Topic |
|---|---|---|
| `secret-requested` | Before the policy answers, for each secret of a command, a request or a signature | none |
| `secret-used` | After Clubmate allowed a use | `secrets.used` |
| `secret-denied` | After you, a hook or a rule refused a use | `secrets.denied` |
| `secret-leak-seen` | A value came up in a session and was masked | `secrets.leak` |
| `secret-changed` | A secret, its rules or its grants changed; once for each workspace where the secret works | `secrets.changed` |

- The last four take a script of this Mac or an action. Topic payload: `{workspace, session?, secret, mode, decision?}`; `secrets.changed` has `{values, workspace, secret, decision}`. The one without `workspace` is for other plugins and starts no trigger.
- **`secret-requested` decides.** Only a script of this Mac can: never a script in a repo, since an agent can change a repo, and never an action. A build with the Hooks plugin off has no such hook.
- **Input:** one JSON object on stdin: `{event, at, caller: {kind, session?, title?, workspace, parent?, job?}, secret: {name, kind, policy}, mode, target, argv?, path?, cwd?, hidden?, profile?, sign?: {format, summary}, policy}`. `profile` is the `.env` profile that the use names (`shop · dev`). `target` is the whole text here, not cut as in the audit log; `hidden` names what the script does not see: `query`, `headers`, `body`, or `target` when the Keychain did not give the values to mask. `policy` is what Clubmate would do without the hook: `allow`, `ask` or `deny`. The other events have `decision` and `why` in its place. The target is masked as in the audit log; no value is in the input, and the script's environment has no `CLUBMATE_*` and no name of a stored secret.
- **Answer:** one JSON object on stdout: `{"decision": "allow" | "deny" | "ask" | "defer", "reason": "…"}`. `defer` leaves it to the policy.
  - A hook can always be stricter. `ask` shows a card with your answer for this one use, also when a grant exists; in your own terminal it is a dialog on the Mac. A job that runs by itself has nobody to ask, so `ask` refuses it.
  - `allow` widens the policy only when the secret has **Hook may allow** on (edit sheet, off by default). It never lets a signing key sign outside its rules, and it does not count when `hidden` holds `target`. After the answer Clubmate checks the secret and its rules again.
- **No answer:** a script that fails, takes more than 5 seconds, prints something else or changed on disk counts as `ask`, and a job is refused. Clubmate posts one notification for each new failure.
- The audit record has the reason and the SHA-256 of the script.

Example, no production secret at night:

```bash
input=$(cat)
name=$(printf '%s' "$input" | /usr/bin/plutil -extract secret.name raw -)
hour=$(date +%H)
if [[ $name == *_PROD && $hour -lt 8 ]]; then
  echo '{"decision": "deny", "reason": "no production secrets at night"}'
else
  echo '{"decision": "defer"}'
fi
```

## Masking

Text that Clubmate shows or stores replaces a stored value with `‹NAME›`. The mask knows the value as it is, URL-encoded (with the rules of Go, JavaScript and Python), in hex, in a JSON string and in base64 (also when other bytes stand before it), also when the value comes in two writes. The longest value wins when one holds another.

- A start of a value that is shorter than 8 characters is shown after a pause of 200 ms, so a prompt does not wait; the rest is still masked when it comes.
- A value under 8 characters is not masked, and base64 is masked from 12 characters.
- **A value with several lines** (a PEM key, a service account, a kubeconfig, a `.netrc`) is masked as a whole, and these parts of it are masked when they show alone:
  - each word of 24 or more base64, base64url or hex characters. In a key between `BEGIN` and `END` this is each line, but not the first line of an OpenSSH key, which is the same in many keys, and its last line only when it holds bytes of the key. Outside a key, a word with no digit, a name (`GOOGLE_APPLICATION_CREDENTIALS`, `my-production-cluster-east-1`), a path and a word of fewer than 5 different characters (`0x000…0`) are not masked;
  - from 8 characters, the value next to a name with `password`, `passwd`, `passphrase`, `pwd`, `secret`, `token`, `api_key`, `access_key`, `private_key`, `account_key`, `client-key-data`, `credential` or `auth` in it (YAML, JSON, INI, `.npmrc`, `.netrc`), the password in a URL and the last field of a `.pgpass` line.
- **Not masked next to such a name:** `true`, a number, a date, a path, a URL with no password, `$VAR`, `<text>`, the name of a variable (`DB_PASSWORD`), common words such as `required`, `disabled` or `postgres`, and names that end in `id`, `url`, `file`, `type`, `host` and the like. When the name has no `password`, `passwd`, `passphrase` or `pwd` in it, a plain word, a name such as `my-app-tls` and a text with spaces are not masked either.
- **Limits:** a short password next to another name (`value: …`) or in a one-line value (the password of `postgres://app:…@host/db`) is masked only as a part of the whole value. Store such a password as its own secret. A value that starts or ends with spaces is not masked when it shows without them.

### Where it applies

| Text | When it is masked |
|---|---|
| Tool output, tool input, messages, thoughts, plans, questions and permission requests of an agent | Before the transcript log and before anyone reads it (the Mac, the phone, `agents_transcript`, search). The JSON stays whole; ids, kinds, the paths in `locations` and numbers stay as they are. |
| A streamed message | The end of a chunk that can be the start of a value waits for the next chunk, 200 ms at most when it is under 8 characters, else until the message ends. |
| A prompt, from the user or from an agent, also queued, steered or an answer in an ask doc | Before it is queued: the agent gets `‹NAME›` too, so its own transcript file has no value. `agents.prompt` and `agents.new` then reply `text`, the text as sent, and the phone shows it in place of its copy. |
| A session title, a hub post | Before it is stored. |
| An export and an import of a session | Title, queue and log, also entries from before the secret was stored. |
| A memory fact and a Factory note (`memory_write`, `memory.apply`) | Before it is stored. With the secrets plugin on and no answer from it, the write is refused with "try again". |
| A [problem report](reports.md) | The text, the summary, the logs, the transcript and each attached text file, in the copy that is sent. |

- **Leak seen.** When a value of a secret shows up in a session, Clubmate writes one `leak` record for each place (its transcript, a message, the hub). The first one also posts a notification that names the secret, never the value; a later place posts no second one. Change such a secret at its provider when the agent got the value some other way than through Clubmate.
- **It is no secret?** Turn off Mask for it in Settings › Secrets.
- The agents plugin holds the values in memory only and reads them again after each change. When the secrets plugin stops, it keeps the last ones. After a start it waits up to 3 s for them before a prompt goes on, so a resumed turn is masked too.
- **Limits.** A file that the user attaches to a prompt is stored as it is, and the agent reads it; only the transcript is masked. Entries from before the secret was stored stay in the log as they are; an export and a report mask them. The files in an export's `refs.bundle` (git checkpoints) are not masked. A binary file in a report cannot be masked: the sheet leaves it unchecked and names the secret, and the phone's report leaves it out. `memory.import` copies files as they are.

## Audit log

Each use of a secret and each change by the user is one record: time, session, workspace, caller, secret, mode (`run`, `proxy`, `sign`, `fetch`, `change`, `leak`), target, decision, the device of the answer, the reason and the hash of a [hook](#hooks), result and duration. No record holds a value.

- Records are JSON Lines, one file for each UTC day, in `audit/` of the plugin's state dir (folder 0700, files 0600). They are kept 90 days (or 30 or 365: Keep on the Audit tab); older files are removed at start and once a day.
- A use that takes time is written at its start and again at its end with the same id; readers see one record.
- `secrets_audit {secret?, session?, decision?, since?, before?, limit?}` → `{records, more?}`, newest first. An agent sees only its own records and those of the sessions below it.
- **On the phone:** More › Secrets audit shows the same list for all workspaces, with the filters All, Allowed, Denied (by you or by a rule) and Leaks. A tap shows the record with the whole hash and signature. It is read-only: no export, no change.
- `secrets.audit-export {path}` (user only) writes the records to a new file.
- **Not in the log:** uses outside Clubmate, such as an agent's own `gh` or `ssh` login, or `codesign` outside a run.
