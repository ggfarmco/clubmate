# Editor protocol

Any editor can connect to Clubmate. The editor starts the program `clubmate editor` and talks to it on stdin and stdout. Clubmate then opens files in the editor, shows lists of places, reads the selection, asks for unsaved files and shows reviews. This document is all that a client needs. Version: **1**.

**An editor that ends does not close its reviews.** When the editor quits, crashes or is killed, it sends nothing about its reviews: no `review/state` with `closed`. `closed` means only that the user closed this one review while the editor goes on. Clubmate keeps the reviews of an editor that ended and can show them again, except a review with no opener, no card and nothing sent: it ends at the first sweep 30 s or more after its editor went away. A `closed` ends the review for good.

## Start the program

- Command: `clubmate editor`, no arguments. The program is `Contents/Resources/tools/clubmate` in the app, for example `/Applications/Clubmate.app/Contents/Resources/tools/clubmate`. In a terminal of Clubmate it is also in `PATH`.
- Start one program for each running editor process. Do not start a second one while the first one runs.
- stdin and stdout carry the protocol, stderr carries messages for a log. Keep reading stdout and stderr, so that the program never waits for you.
- Pass the environment on as it is. In a terminal of Clubmate it holds `CLUBMATE_WORKSPACE_ID` and `CLUBMATE_SESSION_ID`, which tell Clubmate where the editor runs.
- To disconnect, close stdin. The program sends what it has read and ends by itself; do not kill it.
- When the program ends and the editor goes on, start it again: after 0.2 s, then twice as long each time, up to 5 s; a reply to `initialize`, also an error, sets the time back to 0.2 s. Then send `initialize` again with the same `instance`, and `editor/active` after its reply.
- While Clubmate itself restarts, the program stays and connects again by itself. The editor sees nothing of it.

## Messages

JSON-RPC 2.0. Each message is a header, an empty line and a JSON object in UTF-8, as in the Language Server Protocol:

```
Content-Length: 54\r\n
\r\n
{"jsonrpc":"2.0","method":"editor/active","params":{}}
```

- Write `Content-Length: ` with this case and one space. The number is the length of the body in **bytes** and must be exact: no line end or space after the object. Line ends of the header are `\r\n`.
- One JSON object in a message, no batches.
- A **request** has an `id` and gets one reply with the same `id`: `{"jsonrpc":"2.0","id":7,"result":…}` or `{"jsonrpc":"2.0","id":7,"error":{"code":-32603,"message":"…"}}`. An answer with nothing to say has `"result": null`. The two sides count their ids apart.
- A **notification** has no `id` and gets no reply.
- Both sides send requests. While you wait for a reply, go on reading: a request can come first.
- Ignore fields and notifications that you do not know. Answer an unknown request with the error code `-32601`.
- The `message` of an error is shown to the user as it is, after the name of the editor. Write one short sentence.
- A message that is not valid ends the connection.

## Values

- Paths are absolute. Lines and columns start at 1. A column counts **bytes** of the line in UTF-8, not characters: in `é = 1` the `=` is in column 4.
- A field with a `?` in the tables can be left out.

## Connect: `initialize`

The first message is the request `initialize`. Send nothing else before its reply.

```json
{"jsonrpc":"2.0","id":1,"method":"initialize","params":{
  "protocol":1,
  "editor":{"name":"Pad","version":"3.2"},
  "instance":"b1946ac92492d234",
  "roots":["/Users/me/src/shop"],
  "capabilities":["open","selection"]}}
```

| Param | Content |
|---|---|
| `protocol` | `1` |
| `editor` | `{name, version?}`. The user reads the name in buttons and messages; keep it the same in all versions. It also decides whether files come to this editor, see [Which editor gets what](#which-editor-gets-what) |
| `instance?` | An id of the editor **process**. It stays the same when the program `clubmate editor` or the plugin of the editor starts again, and is new when the editor itself starts again. 16 random bytes in hex are good. Without it the program makes one for its own life |
| `roots` | The folders that are open in the editor, `[]` for none |
| `capabilities` | What the editor can do, from the table below. Clubmate never sends a method whose capability is not in the list |
| `reviews?` | All reviews that are open in the editor now, each as in `review/state`. `[]` says that none is open, and Clubmate then ends the reviews that this same `instance` had open. Reviews of another `instance` stay, so an editor that has just started can send `[]`. **Left out** says "I do not know" and ends nothing. When the editor cannot read its list, it leaves the field out |

The result:

| Field | Content |
|---|---|
| `protocol` | `1` |
| `app` | Version of Clubmate, for a log |
| `nrev` | Path of the program `nrev`, which holds review comments and marks (see [Reviews](#reviews)) |

- The reply can take long: while Clubmate does not run, the request waits. Do not set a timeout; close stdin to give up.
- An error says why Clubmate refused, for example `Open this folder in Clubmate first`. After an error the same program accepts a new `initialize`, for example when the user opens another folder. After a result a second one is an error: send `editor/roots` when the folders change.
- Another version in `protocol` gives an error that names both versions.
- After the reply send `editor/active` once, so that Clubmate knows the file in front.

**Which workspace.** Clubmate takes the workspace from `CLUBMATE_WORKSPACE_ID`, and does not compare `roots` with it. Without the variable, or when it names no workspace, Clubmate takes the workspace that holds the first folder of `roots`.

**Who can connect.** A process that an agent of Clubmate started is refused, with the variable `CLUBMATE_AGENT_SESSION` and also without it: Clubmate looks at the tree of processes under the agent. Two limits, so this check is no wall against an agent that wants to get past it:

- A command typed into the user's own terminal counts as the user's, also when an agent typed it there with `session_send`.
- A process that an agent detached fully (a double fork with `setsid`, and no `CLUBMATE_AGENT_SESSION`) is no longer in the tree under the agent, so it counts as the user's.

## From the editor to Clubmate

| Method | Kind | Params |
|---|---|---|
| `editor/roots` | notification | `{roots}`: the folders after a change, all of them |
| `editor/active` | notification | `{path?, review?}`: the file in front, or the id of the review in front when a review is; `{}` when neither is. After `review/show` and after the user closed a review, what is in front has changed too. Send it on each change, and with the same values when the editor's window gets the focus. The editor that sent it last is the one in use |
| `review/state` | notification | `{id, state, worktree, baseName, base, head?, scope?, shown?, tests?, generated?}`, see [Reviews](#reviews) |
| `review/send` | request | `{id}`: the user pressed Send in the editor. Clubmate opens its own window for it; the editor never sends the review itself. Result: `{}` at once, before the user has sent anything |

When Clubmate starts again, it gets the last `editor/roots`, the last `editor/active` and the reviews that are open now, not the messages in between.

## From Clubmate to the editor

| Method | Capability | Params → result | Reply within |
|---|---|---|---|
| `editor/open` | `open` | `{path, line?, col?}` → `null` | 5 s |
| `editor/locations` | `locations` | `{title, items: [{path, line, col?, text?}]}` → `null` | 5 s |
| `editor/selection` | `selection` | `{}` → `{path, startLine, endLine, text}` or `null` | 2 s |
| `editor/unsaved` | `unsaved` | `{root?}` → `{paths}` | 3 s |
| `editor/reload` | `reload` | `{root}`, a notification | - |
| `review/show` | `review` | `{id, worktree, baseName, base, head?, scope?, layout?, labels, about, file?}` → `null` | 15 s |
| `review/about` | `review` | `{id, about}`, a notification | - |
| `review/layout` | `review` | `{id, layout}`, a notification | - |
| `review/close` | `review` | `{id}` → `null` | 5 s |

- **`editor/open`**: open the file, put the cursor on `line` and `col`, and bring this window of the editor to the front when it has windows of its own. Without `line` keep the position the editor has for this file. When the file is open with changes that are not saved, keep them and only move the cursor. A line or column after the end goes to the last one. The file may not exist yet. How a very large file opens is the matter of the editor. A reply after 5 s is not an error: Clubmate then tells the user that the editor is still opening.
- **`editor/locations`**: show the places as one list that the user can walk through, up to 10,000. Reply once the list is accepted and fill it after that.
- **`editor/selection`**: the text that is selected now, else the last selection. `startLine` and `endLine` are its first and last line, both included; `text` is exactly the selected characters, lines joined with `\n`, and may start or end inside a line. `null` when there is none.
- **`editor/unsaved`**: the files with changes that are not saved, inside `root` and its folders, `{"paths":[]}` for none. Clubmate asks before it switches a branch or removes a worktree. A path in the answer, an error, or no answer in 3 s stops that, and the user reads the name of the editor. Without `root` give all of them, with `""` for a buffer that has no name: Clubmate asks this of an editor in one of its terminals before the terminal closes. So announce `unsaved` only when the answer is quick.
- **`editor/reload`**: files under `root` changed on disk. Read them again, but never one with changes that are not saved. A review on the screen without a `head` also reads its list of files again. Clubmate sends this when the turn of an agent ends, after a switch of the branch, and when it sees that files changed under a review that a terminal on the screen shows. An editor with windows of its own watches the files itself.

### Which editor gets what

To announce a capability is not enough for files and lists: the user chooses one program for files in Settings › Code and terminal › Open files in.

| Method | Which connected editor gets it |
|---|---|
| `editor/open`, `editor/locations` | Only one whose `editor.name` is the name of the chosen editor, letter for letter, and that has the folder of the file in its `roots`. When none fits or it answers with an error, Clubmate starts the chosen program for a file, and shows a list in Neovim while that is on. When the user chose Neovim or a command of their own, no other editor gets files or lists |
| `editor/selection` | The one that has the shown folder in its `roots`; of several, the one used last |
| `editor/unsaved`, `editor/reload` | Each one in the same workspace or with the folder in its `roots` |
| `review/show` | One that announces `review`, whatever its name is: the one that showed this review last, else one that has the worktree in its `roots`. Not when the user chose a command for reviews |

The names that can be chosen: `VS Code` (or `Visual Studio Code`), `Cursor`, `Zed`, `GoLand`, `IntelliJ IDEA`, `PyCharm`, `WebStorm`, `PhpStorm`, `CLion`, `RubyMine`, `Rider`, `RustRover`; for IntelliJ IDEA and PyCharm also the full name of the edition, such as `IntelliJ IDEA Ultimate`. An editor with another name connects and gets the rest of the table, but no files and no lists.

Requests come in order, and a second one can come before you answered the first. After the time in the table the caller got an error; a later reply is ignored.

## Reviews

Only for an editor that announces `review`. A review is the difference between a base and a worktree (or a commit) that the user reads and comments. Clubmate keeps the record of a review; the editor shows it.

**`review/show`**

| Param | Content |
|---|---|
| `id` | Id of the review, such as `rv_0a1b2c3d`. All later messages about it carry the id |
| `worktree` | Folder of the git worktree. Run git there |
| `base` | The commit to compare with, as it is: for a branch Clubmate has already taken the commit where the work left it |
| `baseName` | What the user asked for, `main` for example, or the same commit |
| `head?` | A commit or a branch: the right side, read-only. Without it the right side is the files on disk, with new files that git does not track yet, and the user can edit them |
| `scope?` | The review is one of several of a task: `{id, title, about?: [line], tab, left, right?}`. Show and count only the comments of this scope: pass its `id` to `nrev` as `--scope`, also when a comment is written. Send the object back in `review/state` as it came. An editor that shows comments but cannot keep them apart replies with an error; one that shows no comments accepts the scope |
| `layout?` | `inline` or `split`; without it the editor decides |
| `labels` | `{left, right}`: titles of the two sides |
| `about` | Texts for a heading, each optional: `{title, subtitle, base, changes, recipient, card, tab, about: [line], sent}`. `recipient` is who gets the comments, `sent` the number of comments sent so far, `tab` a short title. Show what you have room for |
| `file?` | The file to start at: its path from `worktree`, the new one when the file was renamed. Select it also when the review is open already. An editor that cannot, or that has no such file in the review, shows the whole review and does not reply with an error |

1. Show the review, or bring it to the front when a review with this `id` is open. When that one has another `base` or `head`, open the new one in its place, and send no `closed` for the old one. Take the new `labels`, `about` and `layout`, and keep the kinds of files that the user switched on.
2. Send `review/state` with `open`.
3. Then reply. A reply without an earlier `open` counts as "not shown".
4. Send `editor/active` with the `review`.

**`review/state`** tells what the editor shows: `id`, `worktree`, `baseName`, `base`, `head?`, `scope?` as they came in `review/show`, and

- `state`: `open`, sent when the review is shown and again after each change of the fields below, and with the same values after the user marked a file or changed a comment, so that Clubmate counts at once; or `closed`, when the user closed the review and the editor goes on (see the top of this document); then `id` is enough.
- `shown?`: the kinds of files the user has switched on: `code`, `tests`, `generated`, and `reviewed` for the files that are marked as reviewed. Clubmate counts the files of the first three kinds that are on, marked or not. Without the field it takes `code` and `reviewed`; start with the same.
- `tests?`, `generated?`: globs of more files that the editor counts as tests and as generated, so that Clubmate counts in the same way. They add to the list of `nrev files`, which knows the usual names such as `*_test.go` and `go.sum`; a file in both lists is generated. `*` and `?` stay inside one folder, `**/` is any folders, `{a,b}` is one of the two. A glob with a `/` inside is compared with the path from the worktree, one that ends with `/` with the name of each folder, any other with the name of the file: `api/**/*.pb.go`, `fixtures/`, `*.snap`.

**`review/about`** brings new facts for the heading. **`review/layout`** says that the window became narrow (`inline`) or wide (`split`). **`review/close`**: close the review without a question, send `closed`, then reply; when it cannot close, reply with an error. Clubmate asks this when the review ends, and also when it goes on in another program; then your `closed` does not end it. For an `id` that is not open reply `null`.

**Comments and marks.** They do not go through this protocol. The program `nrev` from the reply of `initialize` stores them in the git folder of the repo, and Clubmate reads them there. Run it in the worktree of the review; `nrev` without arguments names its commands. `nrev files --json --base <base>` gives the files of the review with their kind and mark; show these to have the numbers of Clubmate. An editor without this can show a review and leave comments out.

**What happens to a review**

| Case | The editor sends | The review |
|---|---|---|
| The user closes it, the editor goes on | `review/state` with `closed` | ends |
| The editor quits, crashes or is killed | nothing | stays; the user can open it again (with no opener, no card and nothing sent it ends 30 s or more later) |
| The editor starts again | a new `instance`, `reviews` `[]` or none | stays |
| Only the program `clubmate editor` starts again | the same `instance`, `reviews` with all that are open | stays when it is in `reviews`, else ends |

## An example

`>` is from the editor, `<` is from Clubmate. Only the bodies are shown.

```
> {"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocol":1,"editor":{"name":"Pad"},"instance":"b1946ac92492d234","roots":["/Users/me/src/shop"],"capabilities":["open","unsaved"]}}
< {"jsonrpc":"2.0","id":1,"result":{"protocol":1,"app":"1.9.0","nrev":"/Applications/Clubmate.app/Contents/Resources/tools/nrev"}}
> {"jsonrpc":"2.0","method":"editor/active","params":{"path":"/Users/me/src/shop/main.go"}}
< {"jsonrpc":"2.0","id":0,"method":"editor/open","params":{"path":"/Users/me/src/shop/cart.go","line":42,"col":3}}
> {"jsonrpc":"2.0","id":0,"result":null}
> {"jsonrpc":"2.0","method":"editor/active","params":{"path":"/Users/me/src/shop/cart.go"}}
< {"jsonrpc":"2.0","id":1,"method":"editor/unsaved","params":{"root":"/Users/me/src/shop"}}
> {"jsonrpc":"2.0","id":1,"result":{"paths":["/Users/me/src/shop/cart.go"]}}
```

A review, from an editor that also announces `review`:

```
< {"jsonrpc":"2.0","id":2,"method":"review/show","params":{"id":"rv_0a1b2c3d","worktree":"/Users/me/src/shop","baseName":"main","base":"4f1c…","labels":{"left":"main","right":"Working tree"},"about":{"title":"Review"}}}
> {"jsonrpc":"2.0","method":"review/state","params":{"id":"rv_0a1b2c3d","state":"open","worktree":"/Users/me/src/shop","baseName":"main","base":"4f1c…","shown":["code","reviewed"]}}
> {"jsonrpc":"2.0","id":2,"result":null}
> {"jsonrpc":"2.0","method":"editor/active","params":{"review":"rv_0a1b2c3d"}}
> {"jsonrpc":"2.0","method":"review/state","params":{"id":"rv_0a1b2c3d","state":"open","worktree":"/Users/me/src/shop","baseName":"main","base":"4f1c…","shown":["code","tests","reviewed"]}}
> {"jsonrpc":"2.0","id":2,"method":"review/send","params":{"id":"rv_0a1b2c3d"}}
< {"jsonrpc":"2.0","id":2,"result":{}}
> {"jsonrpc":"2.0","method":"review/state","params":{"id":"rv_0a1b2c3d","state":"closed"}}
> {"jsonrpc":"2.0","method":"editor/active","params":{"path":"/Users/me/src/shop/cart.go"}}
```

## How the protocol grows

A new method needs a new capability, and a new field is optional, so version 1 grows without a version 2. An editor of today goes on with a Clubmate of tomorrow, and the other way round.

## Inside Clubmate

For work on Clubmate itself; a client does not need this part.

- `clubmate editor` is `internal/cli/editor.go` and `internal/editorbridge`. It holds the present state of its editor (`initialize`, the last roots, the last active file, the open reviews) and no history.
- It calls five hidden commands of the plugin `editors`: `editors.link-open`, `-next` (waits up to 20 s for requests), `-reply`, `-notify` and `-close`. Agents cannot run them, also without `CLUBMATE_AGENT_SESSION`: the core looks at the process tree of the caller. A program typed into the user's own terminal counts as the user's, also when an agent typed it with `session.send`. Notifications and replies go through one queue, one call at a time.
- A failed call or the answer `unknown link` drops the queue and opens the link again with the present state, 0.2 s to 5 s apart. Nothing is sent twice. A request to the editor that was on its way fails for its caller.
- The link goes away with `link-close`, or after 30 s without a `link-next`.
- The callers in Clubmate use commands of `editors`: `editors.open` (the capability `editor.open`), `editors.locations` (`editor.quickfix`), `editors.selection`, `editors.reload` (after a switch of the branch or the worktree, and at the end of an agent's turn) and `editors.guard-switch` (before a switch of the branch, with the top of the checkout), `editors.unsaved` (before a terminal closes) and `editors.leave-worktree` (before git removes a worktree). One function, `Unsaved` in `plugins/editors/internal/links`, answers the last three; a Neovim in a terminal that does not announce `unsaved` counts as unknown, which refuses. An agent has the first two, as `editor_open` and `editor_quickfix`, and gets an offer card. The old names `editor-nvim.open`, `editor-nvim.quickfix`, `editor-nvim.selection` and `editor-nvim.checktime` go on as aliases.
- The user's Neovim in a Clubmate terminal connects in the same way: `nvim/client.lua` ([nvim integration](nvim-integration.md#one-neovim-per-worktree)). It announces `unsaved`.
