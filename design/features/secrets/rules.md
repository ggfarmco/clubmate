# Agent secrets: layout rules (21 Dec 2026)

The layout that `../2026-12-21-agent-secrets.md` leaves to the Designer ("Left to the builder"). It changes no ruling of that document. Where a board and this file differ, this file wins. Where this file and the document differ on behaviour, the document wins.

**Status:** the boards were looked at. Nothing was run in the app: every "host gap" below comes from reading the code at `a7b77d664`.

**Boards:** `S1`…`S8` next to this file. To see them on one page, run this in the clubmate repo: `node scripts/design/boards-page/render.mjs <this folder> build/design/secrets.html`. The commit of task 7 copies this folder to `design/features/secrets/`.

All names, addresses and hashes are examples: public test accounts, public contracts, made-up hashes.

| Surface | Board | Task |
|---|---|---|
| Secrets page | S1 | 7 (Needs you and job grants: 11, `.env` profiles: 19) |
| Add sheet | S2 | 7 (agent request: 9, SSH key and File: 10, API token: 12, Signing key: 14) |
| Edit sheet | S3 | 7 (Key file: 14, Rules row: 17, Hook may allow: 18) |
| Import sheet, profile sheet | S4 | 19 |
| Signer rules | S5 | 17 |
| Audit tab | S6 | 7 |
| Cards | S7 | 5 (value), 17 (signature) |
| Phone audit list | S8 | 21 |

A control shows only when its task has landed. No disabled placeholders.

## 1. For all surfaces

- Existing SDUI nodes and props only. No new node type.
- A row in a form is a **property row**: a horizontal `stack` whose first child is a muted `text` (the key column, 120 pt), then the control. A caption under a control is one more row with an empty muted `text` first. The boards draw the key column a little wider; the renderer's width wins.
- Every `stack` gives its own `gap`: 8 across, 12 between groups, 4 between a label and its rows. The Mac default is 0.
- Button labels end in "…" when a sheet, a popover, a page or a confirm follows.
- One primary button per pane: Add secret…, or the last button of a sheet.
- Tones: `danger` for leak seen and field errors, `warning` for a short value, a refused job and blind signing. Allowed, denied and changed have no tone.
- Names, not ids: a session shows its title, a job its name, a workspace its name.
- No tree holds a value, a part of a value or its length.
- Times: `2 min ago` in lists, `Today 13:22:07` in a record.
- Keys: ⌘↩ sends a sheet or saves the rules, ⎋ cancels. Lists use the standard keys (↑↓ j k, ↩, /). No other key. Declare them in `plugins/secrets/plugin.json` and `docs/shortcuts.md`.

### Kind and policy words

| Kind | Word | Icon | Caption in the Kind row |
|---|---|---|---|
| `http` | API token | `globe` | Clubmate adds it to each request. The agent never holds it. |
| `env` | Env value | `terminal` | One command gets it in its environment. Its output comes back masked. |
| `ssh` | SSH key | `key` | One ssh, scp or git command can sign in with it. |
| `file` | File | `doc` | One command gets the path of a temporary copy. |
| `signer` | Signing key | `signature` | It signs inside Clubmate and never leaves it. |
| `reference` | Name only | `tag` | It stays where macOS keeps it. Clubmate records each use. |

| Policy | In "Ask me" | In the list |
|---|---|---|
| `session` (default) | Once per session | per session |
| `each` | On every use | every use |
| `auto` | Never, only record it | auto |
| signer with rules | no row | rules |
| signer with no rules | no row | every signature asks |
| `reference` | no row | nothing |

Caption of "Ask me" for `session`: "The answer also covers the sessions below that session." No caption for the other two.

## 2. Secrets page (`secrets.settings`)

Root: a vertical `stack`. Its children, in this order:

1. Horizontal `stack`: `tabs` `segmented` (Secrets, Audit), a gap, `button` "Import .env…", `button` "Add secret…" (`primary`).
2. Muted `text`, word for word: "Keeps values out of agent transcripts. An agent that tries can still read the Keychain until agent sandboxing is on."
3. **Needs you**, one row for each refused job and secret: "Nightly release could not use GH_TOKEN", `button` "Allow for this job", ghost `button` "Dismiss". One caption under the group: "A job that runs by itself does not wait for an answer. It needs a grant that stays." Allow makes the standing grant and removes the row. Dismiss only removes the row and its Needs you entry. For a signing key there is no Allow; the button is "Rules…", because a job signs only inside the rules.
4. The secrets: one `list` with `focus` (a picker, so the arrow keys move and do not open), `filter` `{placeholder: "Filter secrets", minRows: 8}`, sorted by name.
5. **Found in the environment**: one row for each name with `button` "Import…" (opens Add with kind Env value and the name filled in; the plugin reads the value itself and the Value row says "from the environment"). Caption: "Agent sessions can read this value now. After the import, new sessions start without it." A name that an agent signs in with has no button; its row says "Codex uses it for its own sign-in, so it stays."
6. **.env profiles**: a picker `list`; label "clubmate · dev", caption "8 values · served as .env", detail the last use. ↩ opens the profile sheet.
7. **Jobs with a grant**: job name and kind, secret name, ghost `button` "Remove". Then `button` "Allow a job…": a popover `form` with two selects, Job and Secret, and `button` "Allow". Signing keys are not in the Secret select.

Groups 3, 5, 6 and 7 show only when they have rows. "Allow a job…" shows when there is at least one job and one secret; with no grant yet it is the only row of its group.

**List item:** `label` the name · `icon` by kind · `caption` = kind, facts, scope · `detail` = policy, last use · `badge` only `short` with `tone: warning`.

| Kind | Facts in the caption |
|---|---|
| API token | host · methods when limited |
| Env value | programs, or "any program" · "Codex keeps it for its own sign-in" when it is not dropped |
| SSH key | for ‹hosts› |
| File | its path goes to ‹ENV NAME› |
| Signing key | algorithm · short address · "signs 2 formats" (number of ticked formats) or "no rules" |
| Name only | the name that macOS has |

Scope is last and only when limited: "only clubmate", "only clubmate + 2". Never used: "never used".

**Row menu:** Edit… · Rules… (signing key) · Show in Audit · Delete….

**Empty:** no filter and no list. `empty` with icon `key`, title "No secrets yet", text "Add a token or a key. Agents use it by name and never see the value.", `button` "Add secret…". The button in the top row is then `secondary`, so that the page has one primary.

**Many secrets:** all rows go in one list; the page scrolls. A long name tail-truncates, the caption truncates before the detail.

## 3. Add sheet

A `form` with `sheet: true`, id `secret/add/<n>`, where `<n>` goes up on each opening. Rows for each kind, in this order:

| Row | API token | Env value | SSH key | File | Signing key | Name only |
|---|---|---|---|---|---|---|
| Kind (`select`, own action) | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ |
| Name | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ |
| Value (`secure`) | ✓ | ✓ | | | | |
| Key file / File (`drop`) | | | ✓ | ✓ | | |
| Key, From, Algorithm (§ 3.2) | | | | | ✓ | |
| Stands for (`select`) | | | | | | ✓ |
| Base URL, Sent as, Methods, Paths | ✓ | | | | | |
| Env name | ✓ | ✓ | | ✓ | | |
| Programs, Mask | | ✓ | | | | |
| Hosts | | | ✓ | | | |
| Ask me | ✓ | ✓ | ✓ | ✓ | | |
| Works in | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ |
| Note | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ |

Action row: "Cancel" (`cancel`), "Add" (`primary`, ⌘↩). Title: "Add a secret". Kind order in the select: as in the table. The default is API token.

- **Name:** upper snake case. Lower case and `-` are changed on save, with no error. Errors: "Use letters, digits and _." · "GH_TOKEN exists. Open it to replace its value."
- **Value:** placeholder "Paste the value", caption "After you add it, Clubmate never shows it again."
- **Sent as:** Authorization: Bearer (default) · Another header… · Query parameter…. The last two add a row: Header ("X-Api-Key: {value}") or Parameter ("key").
- **Placeholders:** Methods "all · or GET, POST" · Paths "all · or /repos/example" · Env name "same as Name" (for API token "none · for tools that read it from the env") · Programs "any · or psql, npm" · Note "What it is for (optional)".
- **Programs caption:** "Shells and inline code (sh, python -c) are refused unless you name them."
- **Hosts:** needed. Error: "Name at least one host."
- **Works in:** All workspaces (default) · Chosen workspaces. The second adds one checkbox `toggle` for each workspace. Error with none ticked: "Tick at least one workspace."
- **Stands for:** the code-signing identities and `notarytool` profiles that the plugin found. None: the row says "No signing identity on this Mac." and there is no Add button.

### 3.1 Files and long values

- A `secure` field turns new lines into spaces, so a key of many lines cannot be pasted. SSH key, File and PEM therefore come from a file: a `textField` with `drop`, placeholder "Drop the file, or type its path". The plugin reads the file. Caption: "Clubmate copies the key to the Keychain. The file stays where it is." (File: "…copies the content…").
- A pasted value that holds "-----BEGIN" is refused: "This value has several lines. Use the kind File, or import it from a .env file."
- File errors: "No file at ‹path›" · "This is not a private key." · "The key has a passphrase. Clubmate cannot use it yet." The last one is a choice of this layout; the document does not speak about passphrases of ssh keys.
- The `secure` field empties itself after a submit. After a refused save the user pastes the value again; the other rows keep their text. The plugin sends every error of the form in one reply.

### 3.2 Signing key

- **Key:** `tabs` `segmented`: Make a new key (default) · Import. `tabs` is not a form field: the plugin keeps the pick with the form id.
- **From** (Import only): Private key (hex) → `secure` field · PEM file → `drop` field · Recovery phrase → Phrase (`secure`), Passphrase (`secure`, placeholder "none"), Path (default by algorithm: `m/44'/60'/0'/0/0`, `m/44'/501'/0'/0'`). Phrase caption: "Clubmate stores only the key made from it, not the phrase."
- **Algorithm:** "secp256k1 · EVM, Hyperliquid, Bitcoin" (default) · "Ed25519 · Solana, Aptos, Sui, ssh" · "P-256 · JWT". Task 16 adds "P-384 · JWT", "RSA · JWT" and "Schnorr · Bitcoin".
- **Rules:** text "None yet: every signature asks", caption "Set them after you add the key."
- After Add the Edit sheet of the new key opens, so that the user sees the address and Rules….

### 3.3 Opened from an agent's request

One muted line on top: "“‹session title›” asks for it: “‹why›”". Name and Kind are filled in and can be changed. `why` is agent text: one line, at most 200 characters, escaped as in § 7.4.

## 4. Edit sheet

The same rows as Add, with these changes. Title: the name. Action row: Cancel ⎋, Save ⌘↩.

- **Kind:** text, no select. Another kind is a new secret.
- **Name:** can be changed. Caption when it was changed: "Agents and profiles must use the new name."
- **Value:** text "set · 20 Dec 2026" and `button` "Replace…". Replace shows the empty field (placeholder "New value") and ghost `button` "Keep the old one". For SSH key and File it shows the `drop` field.
- **Short value:** caption in `warning` under Value: "The value has under 8 characters, so transcripts do not mask it."
- **Hook may allow:** switch, off. Caption: "Your secret-requested hook can say yes without a card." Not for a signing key and not for Name only.
- **Signing key:** Address and Public key as text (middle truncation) with "Copy". Rules: "Signs 2 formats · 2 limits" or "None yet: every signature asks", with `button` "Rules…" (closes the sheet, opens § 6). Key file: `button` "Export key…", caption "Writes the key to a file on this Mac. Anyone who reads the file can sign."
- **Export key…:** a popover `form` with Path (filled in: `~/Downloads/HL_BOT.key`) and `danger` `button` "Write the file" with `confirm` "Write the private key of HL_BOT to a file?". An existing file is refused: "This file exists. Pick another name."
- **Last used:** "2 min ago · Release notes" and ghost `button` "Show in Audit" (closes the sheet; the Audit tab opens with that secret as the filter).
- **Delete secret…:** `danger`, `confirm` "Delete GH_TOKEN?", message "Agents lose it at once. The value cannot be brought back." For a signing key: "Without a copy of the key you lose what its address holds." With profiles that use it, one more sentence: "The profile clubmate · dev uses it."

## 5. Import sheet and profile sheet

One `form` with `sheet: true`, id `secret/import/<n>`, in two steps.

**Step 1**, title "Import a .env file": File (`select`): the `.env*` files that the plugin found by name in the workspace repos, as "clubmate/.env", then "Another file…", which adds Path (`drop`). Caption: "Found in your workspaces: 3 files. For another one, pick “Another file…”." With none found, the sheet opens with Path. Errors: "No file at ‹path›" · "No NAME=value lines in this file." Button: "Read file" ⌘↩.

**Step 2**, title "Import clubmate/.env":

- Muted line: "Each ticked line becomes a secret. Values are not shown."
- One row for each line: checkbox with the env name · a muted note · checkbox "mask". Order as in the file. A line that is not ticked shows "stays in the file" in place of "mask".
- Notes: "plain setting" (mask comes unticked) · "name taken, saved as DATABASE_URL_DEV" (`NAME_PROFILE`; it changes with the profile name on save) · "empty, stays in the file" (no checkbox).
- Profile (default `dev`), caption "Agents run a program with it: cm secrets run --profile dev". Served as (default: the file's name).
- After it: checkbox "Take the lines out of .env; delete it when empty" (ticked), checkbox "Add .env to .gitignore" (ticked; the row is left out when git already ignores the file).
- Ask me, one answer for all lines.
- Errors: "Tick at least one line." · "clubmate has a profile dev. Pick another name."
- A failed save keeps the sheet open: "The Keychain did not save STRIPE_KEY. The .env file is unchanged and no profile was made. Import again to go on."

**Profile sheet**, title "clubmate · dev", read-only: Served as · Run with (`cm secrets run --profile dev -- npm run dev`, Copy) · Values ("DATABASE_URL → DATABASE_URL_DEV", or only the name when they are the same) · `danger` "Delete profile…", caption "The secrets stay." · Close ⎋.

## 6. Signer rules

A page in place of the list, not a sheet: it can be longer than the window. Root: `crumb` (parts Secrets, HL_BOT; leaf Rules; `button` "Back"), then one `form`.

- First line, with rules: "Inside these rules a signature goes out at once. Outside them you get a card for each one." With none: "No rules yet: you get a card for each signature."
- **What it may sign:** one checkbox for each format that the algorithm can sign. A ticked format adds its group.

| Format | Checkbox | Rows of its group |
|---|---|---|
| `hyperliquid-action` | Hyperliquid action | Actions, Coins |
| `evm-tx` | EVM transaction | Chains, Recipients, Methods |
| `eip712` | EVM typed data (EIP-712) | Chains, Domains, Primary types |
| `eip191` | EVM personal message (EIP-191) | none |
| `solana-tx` | Solana transaction | Recipients |
| `psbt` | Bitcoin transaction (PSBT) | Recipients |
| `jws` | JWT | none |
| `digest` | Raw hash | none |

- `Rules` has one list `To` and one list `Chains` for all formats, so Recipients and Chains each show once: in the group of the first ticked format that has them. A format whose rows all stand above gets no group title. Without Chains in the EIP-712 group, a key with only that format ticked could never sign inside its rules.
- Methods takes names that the plugin decodes (`transfer`, `approve`) and selectors (`0x3593564c`), with commas. A plain coin transfer has no method: Methods does not check it, the other rows do. A selector that the plugin cannot decode still asks, also when it is in the list.
- **Lists are text with commas.** `*` means any. **Empty means it asks.** Caption: "* means any. Empty means it asks." `Rules.Check` must follow this: an empty list never means "any", because a signature cannot be undone. This is a choice of this layout (**needs a ruling**, § 13).
- An order counts its price × size in USDC against the limits; a cancel counts nothing.
- Chains: numbers, with a caption that names the known ones ("8453 is Base."). Recipients: full addresses only; caption "Full addresses of accounts and contracts, with commas between them." Error: "0x7099… is not a full address."
- **Limits:** three property rows for each asset: Asset (field, "signed today: 0.02", ghost `button` "×"), One signature, One day (UTC). One row with three fields, as board S5 draws it, is wider than the Settings window. Then `button` "Add an asset". Caption: "An asset that is not here always asks. An unlimited approval always asks." An empty limit asks (placeholder "asks"). Error: "Write a number with a point, for example 1.5."
- An asset that the plugin knows is written with its symbol, any other with its contract address. A symbol that a contract gives itself is never used.
- **Per minute:** number, placeholder "no limit". This is the one empty field that does not ask.
- **Raw hash** works in another way than the other formats, so a line always stands under the checkboxes: "Raw hash is blind signing: nobody can see what is signed. On: a card for each one. Off: refused with no card." It is in `warning` when ticked. Reason: the document refuses a `digest` "unless a rule allows it" and puts a request that cannot be valued outside the rules (**needs a ruling**, § 13). So the tick only lets an agent ask, and a job that runs by itself never signs a raw hash.
- **Personal message, JWT and typed data that moves no token** have no amount (**needs a ruling**, § 13). Until there is one, the strict reading holds: each one is a card, and the page does not draw the two checkboxes EVM personal message and JWT, because a tick would change nothing.
- **Save is explicit:** Cancel ⎋, Save rules ⌘↩. No autosave: a half-typed limit must never be active. Back and Cancel drop the edits with no question, because the plugin does not see unsent edits.
- A format checkbox, "Add an asset" and "×" have their own action and render the page again; the two buttons take `withForm: true`, so the plugin gets the rows as typed. The typed text of the other fields stays (gap 1).

## 7. Cards

The card is the ordinary permission entry. The plugin sends a title and lines of text; the clients draw them.

### 7.1 Title and buttons

| | Value | Signature |
|---|---|---|
| Title (`toolCall.title`; the client puts "Claude wants to use" before it) | `GH_TOKEN` | `HL_BOT to sign` |
| Buttons | Allow once · Allow for this session · Deny | Allow once · Deny |

- Policy `each`: no middle button.
- Confirm after "Allow for this session": title "Allow GH_TOKEN for this session?", text "“Release notes” and the sessions below it use it without asking, until “Release notes” closes."
- The lines go into `rawInput.command`, because lists and notifications read the first line of it (at most 200 characters).

### 7.2 Line 1 is the whole decision

| Use | Line 1 |
|---|---|
| proxy | `GH_TOKEN → GET api.github.com/repos/example/app/pulls` |
| run | `DATABASE_URL → psql -c select 1` (arguments masked) |
| run with a profile | `clubmate · dev, 8 values → npm run dev` |
| `evm-tx`, coin | `Base · 0.2 ETH → 0x…full address` |
| `evm-tx`, token | `Base · 250 USDC → 0x…full address` (the receiver of the token, not the contract) |
| `evm-tx`, approval | `Base · 250 USDC may be spent by 0x…` or `Ethereum · UNLIMITED USDC may be spent by 0x…` |
| `evm-tx`, new contract | `Base · new contract, 0 ETH` |
| `eip712`, Permit or Permit2 | as an approval |
| `eip712`, other | `Base · typed data Mail for example.com` (primary type, domain name) |
| `eip191` | `Message: “Sign in to example.com”` |
| `hyperliquid-action` | `Hyperliquid · buy 0.02 ETH at 3120 USDC` (testnet: `Hyperliquid testnet · …`) |
| `solana-tx` | `Solana · 1.5 SOL → full address` |
| `psbt` | `Bitcoin · 0.015 BTC → full address`, and `+ 2 more outputs` when there are more |
| `jws` | `JWT for ‹aud› as ‹sub›` |
| `digest` | `Blind signing: 0x…64 hex digits` |

- Addresses are always whole, on every line, on every client. The user compares them.
- Several transfers in one payload: line 1 has the first one and "+ N more"; each other one has its own line right after line 2.
- A chain that the plugin does not know: `Chain 12345 · …`.
- A Solana message and a PSBT do not name their network. Do not write "mainnet" on those cards.
- A token that the plugin does not know: `250000000 units of token 0x…`, never with a symbol or decimals.

### 7.3 The next lines

- **Line 2:** `Why it asks: ` + the reason of `Rules.Check`: over the limit of 100 USDC for one signature · over the limit of 1000 USDC for one day (UTC) · more than 30 signatures in a minute · the recipient is not in the rules · chain 1 is not in the rules · no limit for WETH · an unlimited approval always asks · the method 0x3593564c is not decoded · no rules yet · a raw hash always asks.
- `digest`: line 2 is "Nobody can see what this hash signs. Allow it only if you made it yourself.", line 3 the reason.
- **Then the details:** Method and contract · Not decoded (`612 bytes of arguments`) · From · Network fee (`at most …`) · Nonce. EIP-712: Contract, then each field of the message. Hyperliquid: Order type, Reduce only, Vault. JWT: Issuer, Expires. A message: its full text.
- The phone shows three lines and then "Hidden: N more lines · Show all". Nothing that the decision needs stands after line 3, except "Not decoded", which line 2 already names.

### 7.4 Text from the agent

Message text, domain names, JWT fields, arguments and `why` come from the agent. Escape new lines, control characters and characters that change the text direction (`\n`, `‮`), so that they cannot make a false line such as "Why it asks:". Put them in “ ”. On line 1 cut them at 80 characters; the whole text is in the details.

## 8. Audit tab

Same root and top row as § 2; the button is "Export…" and the protection line is left out.

1. Three selects, each with its own action: "All secrets" + names · "All sessions" + titles (the 50 latest) · "Every decision", Allowed, Denied, Refused, Leak seen, Changed.
2. A picker `list` with `section` rows by day: Today, Yesterday, then "19 Dec 2026". Newest first.
3. After 50 rows, a last row "Show 50 more · 312 left".
4. **Keep:** `select` 30 days, 90 days (default), 1 year. Caption: "Not here: uses outside Clubmate, such as your own gh or ssh sign-in."

**Item:** `label` the secret · `caption` "‹who› · ‹target›" · `detail` "‹decision› · 14:02" · `icon` by mode.

| Mode | Icon | Target |
|---|---|---|
| `proxy` | `globe` | method, host and path |
| `run` | `terminal` | program and arguments, masked |
| `sign` | `signature` | line 1 of § 7.2 |
| `fetch` | `arrow.down` | none; who is "Voice plugin" |
| `change` | `pencil` | "policy: auto → once per session", "value replaced", "added", "deleted" |
| `leak` | `eye`, row `tone: danger` | "seen in the transcript, masked" |

Decision words: allowed · denied (by the user) · refused (by a rule, with no card) · leak seen · changed. A refused job has `tone: warning`.

**A record** (↩ or a click): a read-only `form` with `sheet: true`, title the secret, only the rows that have a value: When · Who (session · workspace) · How ("Signature · EVM transaction", "Request", "Command") · What (`text` `block`) · Decision ("Denied by you · iPhone", "Allowed by the grant of this session", "Allowed by the rules") · Rule or Hook · Payload hash, Signature, Transaction (middle truncation, Copy) · Took. Close ⎋.

**Export…:** a popover `form`: Path (filled in: `~/Downloads/clubmate-secrets-audit-2026-12-21.jsonl`), text "312 records, no values", `button` "Export". It uses the filters. An existing file is refused as in § 4.

**Empty:** title "No records yet", text "Each use of a secret shows here for 90 days." With filters: "No records match these filters." and `button` "Clear filters".

## 9. Phone: Secrets audit (section `secrets.audit`)

- `.sidebar`: `tabs` All · Allowed · Denied · Leaks (with the count when it is not 0), then the same `list` with day sections. "Denied" holds denied and refused. No selects, no Export, no Keep.
- A tap opens `.main`: the same record as a `form` with property rows, addresses and hashes whole.
- Read-only: no action except filter, open and "Show 50 more".
- Empty: as § 8.
- `recordView` and `auditItems` are one function each in `view_audit.go`, for the tab and the section.
- A store-build phone does not list the section. Nothing new shows there.

## 10. Host gaps

All from reading the code. The first four must land before or with task 7, or the sheets do not work.

| # | Gap | Where | Change | Task |
|---|---|---|---|---|
| 1 | A re-render loses what the user typed: `SDUISettingsRows` gives each `SDUIView` a new `ComposerDrafts()` | `client/Clubmate/App/SettingsRow.swift` | one `@State` `ComposerDrafts` in `SDUISettingsRows`, passed down. Not the window's store: that one keeps the text of a cancelled form, here a secret | 7 |
| 2 | A `form` sheet has no height limit and no scroll; the API token sheet on Edit is near 600 pt | `client/Clubmate/SDUI/FormSheet.swift` | max height 520 as `SheetNodeView`, rows scroll, action row stays | 7 |
| 3 | Settings draws with gutter 0: list text touches the accent bar, form rows have no space between them | `client/Clubmate/App/SettingsRow.swift` | draw `list`, `form` and `crumb` rows with the normal gutter | 7 |
| 4 | A `sheet` node is not presented in Settings | same file | none: use `form` with `sheet: true` | 7 |
| 5 | The keyboard cursor of a `list` cannot scroll the Settings page | `SettingsPageBody` | give `scrollProxy` through `ScrollViewReader` | 7 |
| 6 | The client renames standard permission options ("Always allow…", "Reject"), so "Allow for this session" and "Deny" do not show | `permissionOptions`, `plugins/agents/transcript_view.go:915` | keep the given names for cards of the secrets plugin | 5 |
| 7 | The confirm of `allow_always` has the fixed title "Always allow?" | `PermissionCardView.swift` | title and text of § 7.1 for these cards | 5 |
| 8 | A phone shows its session wording only when the option name contains "during this session" | `alwaysConfirm`, Companion | send the option name "Allow GH_TOKEN during this session"; the card label stays "Allow for this session" | 5 |
| 9 | Settings adds Font rows to a plugin that has a section | `PaneFontRows.has` | leave `secrets` out | 21 |
| 10 | SDUI has no open or save panel | — | path fields as above; a panel is a later change | — |

`list`, `tabs`, `crumb` and `form` have no user in Settings today, so all four are unverified there. When a picker list does not work in Settings, the fallback is one horizontal `stack` for each secret (name, facts, `button` "Edit…"), with no filter.

## 11. What the visual check must look at

The page with 80 secrets, with the longest name and with none · each of the six kinds in Add and Edit · a kind change after the value was typed (gap 1) · the Edit sheet of an API token with 10 workspaces (gap 2) · Import with 40 lines · the rules page with every format ticked · the cards on the Mac and the phone, with a 42-character address on the narrowest phone · Mate dark and light · interface font +4.

## 12. Not drawn

- **Taking back a session grant.** The document has no such action. A grant ends when its session closes.
- **The hook editor.** It is on the Hooks page (task 18).

## 13. Needs a ruling in Developer: plan

These three change `Rules.Check`, not only the layout. The page is drawn for the pick in the second column.

| Question | Pick here | Why |
|---|---|---|
| What does an empty list in the rules mean? | it asks; `*` means any | a signature cannot be undone, and a forgotten field must not open the key |
| What does the Raw hash tick do? | an agent may ask; each one is a card; off means refused with no card | the only reading that fits all three sentences of Part I § 11 on `digest` |
| Can a message or a JWT be signed with no card? | no, until ruled | Part I § 11: what cannot be valued is outside the rules. The cost: a job that runs by itself cannot sign in with a JWT key |

Smaller picks, no ruling needed: an ssh key with a passphrase is refused · a name that an agent signs in with has no Import button · Name only entries are added by hand from the found list, not by themselves · an empty Per minute means no limit, a wrong one is an error.
