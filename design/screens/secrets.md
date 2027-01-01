# Secrets, Mac, and its audit on the iPhone and the iPad

Source: `plugins/secrets/{screens,view,view_sheet,view_signer,view_import,view_rules,view_jobs,view_audit,view_phone,envnames,request,standing}.go`, `plugins/secrets/plugin.json`, `docs/secrets.md`. Checked the empty list, Audit tab, Add and Import sheets in the Mac test app. The other states below come from the code.

‹…› is a value. No text on any of these pages holds the value of a secret.

## Page: secrets

| Today | Place | Device |
|---|---|---|
| Switch Secrets and Audit, filter, then open a record | The window keeps the tab and filters when the sheet closes. | Mac |
| Add from an agent request, then Show in Audit | The Mac opens the requested sheet even when Settings is closed. Show in Audit closes the sheet and filters the log by the secret name. | Mac |
| Lose the connection with an edit form open | The name and other ordinary fields stay. The value, key and phrase clear. | Mac |
| Settings › Secrets | Settings | Mac |
| "Secrets" / "Audit" | top, left | Mac |
| "Import .env", "Add secret" | top, right | Mac |
| "Keeps values out of agent transcripts. …" | under the tabs | Mac |
| **None**: "No secrets yet", "Add a token or a key. Agents use it by name and never see the value.", "Add secret" | page | Mac |
| **A job was refused**: "Needs you"; a row for each with "Allow" (or "Rules" for a signing key) and "Dismiss"; "A job that runs by itself does not wait for an answer. …" | above the list | Mac |
| Row: name; kind, host or programs, "‹agent› keeps it for its own sign-in", "only ‹workspace›"; how it asks and the last use; badge "short" | list | Mac |
| "Filter secrets", from 8 secrets | list | Mac |
| Click or ↩: the form of the secret. Menu: "Edit", "Rules" (signing key), "Show in Audit", "Delete" | row | Mac |
| "Found in the environment": a name with "Import" | under the list | Mac |
| ".env profiles": name, number of values, "served as ‹file›", last use; a click opens the profile | under the list | Mac |
| "Jobs with a grant": job, secret, "Remove" | under the list | Mac |
| "Allow a job": "Job", "Secret", "Allow" | panel of the button | Mac |
| Result of an export in grey ("‹n› records written to ‹path›"); an error of a press where it was pressed | under the tabs | Mac |

## Form of a secret

| Today | Place | Device |
|---|---|---|
| "Add a secret" or the name; "“‹session›” asks for it: “‹reason›”" when an agent asked | sheet | Mac |
| "Kind": API token, Env value, SSH key, File, Signing key, Name only; one sentence on each. Fixed in an edit, as "Name" is | sheet | Mac |
| "Value": hidden field; "from the environment"; in an edit "set · ‹date›" with "Replace" and then "Keep the old one" | sheet | Mac |
| "The value has under 8 characters, so transcripts do not mask it." | sheet | Mac |
| API token: "Base URL", "Sent as" (Bearer, another header, query), "Header" or "Parameter", "Methods", "Paths", "Env name" | sheet | Mac |
| Env value: "Env name", "Programs", "Mask" | sheet | Mac |
| SSH key: "Key file" (a file can be dropped), "Hosts". File: "File", "Env name" | sheet | Mac |
| Signing key, new: "Make a new key" / "Import"; "From" (Private key, PEM file, Recovery phrase); hidden "Private key", "Phrase", "Passphrase"; "PEM file"; "Path"; "Algorithm" | sheet | Mac |
| Signing key, edit: "Algorithm", "Address" and "Public key" with "Copy", "Rules", "Export key" with a path and "Write the file" (asks first) | sheet | Mac |
| Name only: "Stands for", a choice of the signing identities; "Looking on this Mac", "No signing identity on this Mac." | sheet | Mac |
| "Ask me" (Once per session, On every use, Never); in an edit "Hook may allow" | sheet | Mac |
| "Works in": All workspaces, or Chosen workspaces with a tick for each; "a deleted workspace" | sheet | Mac |
| "Note"; in an edit "Last used" with "Show in Audit", and "Delete secret" (asks first) | sheet | Mac |
| An error of the save, in red, with the name of its field ("Name: Use letters, …") | sheet | Mac |
| "Cancel", "Add" or "Save" (⌘↩) | foot | Mac |
| A new signing key opens in the edit form after "Add" | – | Mac |

## Import of a .env file

| Today | Place | Device |
|---|---|---|
| "Import a .env file": "File", a choice of the files found in the workspaces, "Another file" with "Path" (a file can be dropped); "Looking in your workspaces" | sheet | Mac |
| "Read file" (⌘↩), then "Reading" | foot, sheet | Mac |
| "Import ‹folder›/‹file›", "Each ticked line becomes a secret. Values are not shown." | sheet | Mac |
| A row for each line: tick, name, note ("plain setting", "stored already as ‹name›", "saved as ‹name›"), "mask"; "stays in the file" when it is not ticked; a line that cannot go in shows why | sheet | Mac |
| "Profile", "Served as", "Ask me", "Take the lines out of ‹file›", "Add ‹file› to .gitignore" (only when git does not ignore it) | sheet | Mac |
| **The file changed after it was read**: an error and the new lines; what was picked stays by name | sheet | Mac |
| **Done**: "‹folder› · ‹profile› is ready with ‹n› values. …" and "Close" | sheet | Mac |
| "Cancel", "Import" (⌘↩) | foot | Mac |

## Profile

| Today | Place | Device |
|---|---|---|
| Name, "Served as", "Run with" and "Copy", its values, "‹name› · deleted, so the profile does not run" | sheet | Mac |
| "Delete profile" (asks first), "The secrets stay.", "Close" | sheet | Mac |

## Rules of a signing key

| Today | Place | Device |
|---|---|---|
| "Secrets › ‹name› › Rules", "Back" | takes the place of the page | Mac |
| "What it may sign": a tick for each format; the warning about "Raw hash" | page | Mac |
| Lists of the ticked formats: Actions, Coins, Methods, Domains, Primary types under the name of their format, then Chains and Recipients once for all formats, each with its hint | page | Mac |
| "Limits": Asset, "signed today: ‹amount›", One signature, One day (UTC), "×"; "Add an asset", up to 8 new ones in one save; "Per minute" | page | Mac |
| "Cancel", "Save rules" (⌘↩); an error with the name of its field | foot | Mac |

## Audit

| Today | Place | Device |
|---|---|---|
| Choices "All secrets", "All sessions", "Every decision" | top | Mac |
| "All", "Allowed", "Denied", "Leaks ‹n›" | top | iPhone, iPad |
| Records by day, newest first: secret, who, what, decision and time; a leak in red, a missing grant in amber | list | all |
| "Show ‹n› more · ‹m› left", 50 at a time up to 1,000; then "‹n› older: use a filter or Export" | under the list | Mac |
| The same, then "‹n› older: see Settings › Secrets on the Mac." | list | iPhone, iPad |
| A record: When, Who, How, What, Decision, Hook, Result, Took; for a signature Content, Payload hash, Signature, Transaction, with "Copy" on the Mac | sheet; a page on the phone | all |
| "Keep" 30 days, 90 days, 1 year | under the list | Mac |
| "Export": path and "Export"; off with no record | top, right | Mac |
| **None**: "No records yet"; **no match**: "No records match these filters." with "Clear filters"; on the phone "No records match this filter." | list | all |
| The list stands in the left column over More with the Inbox in its bar; the picked record is at the right, its row is marked. **Nothing picked**: "No Record Selected", "Pick a record to open it." | left column, right part | iPad |
| The page of a record has the name of the secret as its title | text, bar | iPhone, iPad |
| Row "Secrets audit" (key) | More | iPhone, iPad |

## Where the state lives

| State | Where |
|---|---|
| Tab, filters, how many records, the open secret, file, profile, rules and record | the address of the page, on each client |
| All fields of a form, ticks and masks of an import, new limits | the client; a typed value only in its memory |
| Result line of an export or an import | memory of the plugin, named by the address of the page that acted |
| Values | Keychain only |
| Names, kinds, grants, profiles, the request of an agent until its secret is stored | storage of the plugin |
| Records | files of the plugin, one for each day |
