# Docs viewer

The `docs` plugin (`plugins/docs`) shows a Markdown or mermaid file rendered, or an HTML page (an artifact, see § Artifacts) running with JS, in a popup over the workspace on the Mac, and gives the phone the same HTML over remote. It renders with `pkg/docrender` (GFM, footnotes, highlighted code, mermaid fences as `pre.mermaid`, local images inlined) into a `document` node; the clients only draw it.

## Commands

| Command | Args | Agent | Remote | Result |
|---|---|---|---|---|
| `docs.open` | `{path, session?, gated?, from?}` (`path` may end in `#anchor`) | yes (MCP `docs_open`) | no | `{path, note?, delivered?}`. Agents get a note about the offer. Direct opens report whether a client showed the file. |
| `docs.read` | `{path}` | no | yes | `{path, title, html, rev, kind}` |
| `docs.list` | `{session?, ifNoneMatch?, since?}` | no | yes | `{docs: [{path, rel, kind, modified, agent}], truncated, etag}`, or `{unchanged: true, etag}`, or with `since` `{docs, removed, order?, cursor, delta, truncated}`; see § Docs list |
| `docs.version` (hidden) | `{path, exact?}` | no | no | `{path, sum, text}`: the source as it is in the file now, and its SHA-256, for [Review in place](#review-in-place). `exact` reads only this file, by its absolute path, and never the landed copy of a removed worktree |
| `docs.restore` (hidden) | `{path, from, text}` | no | no | `{restored, sum}`: writes `text` when the file still has the SHA-256 `from`, else writes nothing. Only the `agents` plugin calls it, for a person who takes a change back; any other caller, an agent too, is refused before the file is read. It keeps the rights of the file, compares the sum again right before the write, and refuses a wiki page, a stored copy of a card and a file that nobody may write |
| `docs.names` (hidden) | none | no | no | `{items}`: the docs of `docs.list` with no limit of 2000, for [⌘K](command-palette.md#names) |

- A relative `path` in `docs.open` is resolved against the worktree of `session` (default the calling agent session, from `agents.sessions` field `worktree`), else the workspace's first folder (home, never a switched worktree). In `docs.read` it is resolved against that folder.
- A `path` that does not exist inside the worktree of an agent session (`agents.sessions` field `worktree`, closed sessions too; the longest one that holds it) at `<repo>/.worktrees/<branch>/<subdir>` (`<subdir>` is the workspace folder's path in its repo, empty for the repo root), when that worktree is gone (no `.git` in `.worktrees/<branch>`), opens the same relative path in the workspace folder of the main checkout when that file is there; the path is compared with symlinks resolved: a doc card of a child whose branch landed and whose worktree was removed opens the landed copy. This holds for `docs.open`, `docs.present`, `docs.read`, and a link followed in a doc. While the worktree is there, or with no session for it, a missing file stays `not found`.
- `path` in a result is absolute with symlinks resolved; `title` is the first `# heading` (an artifact's `<title>`), else the file name without extension; `kind` is `markdown` or `artifact`.
- Errors are exactly `not in workspace`, `not a document`, `too large` and `not found`.

## Docs list

`docs.list` decides which docs a list shows and in what order; the Mac picker and the phone show it as returned.

- First the docs agent sessions wrote (`agents.docs`, see [agents](agents.md#docs-in-the-transcript)), newest first, with `agent: true`. Then, without `session`, every other doc of each folder's own checkout (home) that git does not ignore (`git ls-files -co --exclude-standard`; a folder outside git is walked, skipping dot dirs, `node_modules` and the home dir's children, like `search.files`; a file inside another folder of the workspace is listed under that one only), sorted by `rel`.
- With `session`: only that session's docs.
- Only files that exist, are docs (`pkg/docext`) and are in scope (§ Scope) are listed, each once; a doc an agent wrote and deleted is gone.
- `path` is absolute with symlinks resolved; `rel` is relative to its folder's path, prefixed with the folder's name when the workspace has several (like `search.files`), else the absolute path (uploads, another worktree outside the folder); `kind` is `markdown` or `artifact`; `modified` is the file's mtime in RFC 3339 (UTC, seconds).
- At most 2000 docs; `truncated` is true when more exist.
- `etag` is a hash of `docs` and `truncated`. A call with `ifNoneMatch` equal to the list's etag gets only `{unchanged: true, etag}`; the phone sends it only for a list that it got from an older Mac without `since`; with this Mac it uses `since`, so an unchanged list costs a few bytes.
- `since` returns `{docs, removed, order?, cursor, delta, truncated}` instead (`ifNoneMatch` is then ignored): `since=""` gives every doc and a `cursor`; an earlier `cursor` gives only the docs whose row changed after it (`delta: true`), the `removed` paths, and `order` (every path in list order) only when the order changed. Each call hashes every row against the last call's (`plugins/internal/delta`), so a doc's `modified` changing makes it changed. The workspace list's counter lives in the plugin's storage (`delta/docs/<workspace>/…`, one key per doc, so the first call after an upgrade writes up to 2000 keys) and survives restarts; a list with `session` keeps its own counter in memory, so after a restart its first `since` call gives everything. A cursor from another epoch, above the head or older than the 256 removals kept gives everything again without `delta`.

## Scope

A path is allowed when, symlinks resolved, it is inside one of the workspace's folders (its path or selected worktree), the same folder in any other worktree of its repo (`git worktree list`), or the uploads dir of one of the workspace's agent sessions (`<state>/plugin-data/agents/uploads/<session>`, sessions as `agents.sessions` lists them; another workspace's upload is out of scope). The project wiki of each of the workspace's folders (`~/.clubmate/wiki/<project>`, see [wiki.md](wiki.md)) is in scope too, its `.agents/` notes included; another project's wiki is not. Anything else is `not in workspace`, including a symlink inside a repo that points out of it. Only `.md`, `.markdown`, `.mmd`, `.html` and `.htm` open (`not a document`, also for a directory, a FIFO, a socket or a device, which are never read; the rule is `pkg/docext`); a file over 4 MiB is `too large`. Git-ignored files are allowed. Links and images inside a doc go through the same check: an out-of-scope link shows as plain text, an image as its alt text.

**A copy of a card's document.** The Factory keeps a read-only copy of each version of a card's documents in `<state>/plugin-data/factory/dossier/<workspace>/<card>/`. `docs.open`, `docs.read` and `docs.present` open the copies of their own workspace's cards; another workspace gets `not in workspace`. For a person who is not the owner this also asks Factory for the card as that person (`factory.card`) each time a document opens or draws, its links and images included: a card on a board they do not see, or no answer from Factory, is `not in workspace` too. The document of a question to one person (`docs.asked`) has its own grant. `docs.list` and `docs.names` leave them out, and `openFile` is refused, since the editor would open a file that nobody may change.

## Links

- an in-scope `.md`/`.markdown`/`.mmd`/`.html`/`.htm` → `clubmate-doc:<abs path>[#anchor]`; online it sends `openDoc` on `docs.doc`. Offline the Companion opens the destination on the device
- another in-scope file → `clubmate-file:<abs path>`; clicking it sends `openFile`, which runs `editor.open {path}`
- `card #47` in a document of the shown workspace opens that Factory card (the client closes the popup); a bare `#47` and a number in code stay text ([Task links](agents.md#task-links))
- `http(s)` is kept and opens outside the app; `#anchor` scrolls in place; anything else is plain text

Images: `png jpg jpeg gif webp svg` whose first bytes match the type, at most 2 MiB each and 8 MiB per doc; above that the alt text and `image too large`.

## Popup

The plugin declares section `docs` with `rail: false`, so it has no dock slot, and its routes (`plugins/docs/screens.go`). The Mac shows `docs.doc` in a popup; the phone pushes it as a page. The stack of open docs, Back and the zoom belong to the client, so two docs on two clients do not touch each other.

- `docs.doc {path, anchor?, grant?}`: a vertical `stack` of a `header` (the file name, since the doc's own `# heading` is the first line of the page) and a `document` id `doc` (`path`, `rev`, `size: fill`, `anchor`, `kind: artifact` for an artifact). Images are `blob:<sha256>` addresses that the client loads with `ui.blob`.
- `docs.recent`: the docs of `docs.list` (at most 500); a row pushes `docs.doc`.
- Esc and ⌘W close the popup while it has focus (also in its popped-out window); ⌘W does not reach the terminal or window under it. While a diagram is enlarged (§ Zoom), Esc closes only the diagram. With [threads](#review-in-place) one press leaves one thing, the top one first.
- ⇧⌘J (Switch Popup Focus) leaves the popup for where focus was before it and comes back: the panel hides on the way out (the plugin is not told; doc, Back stack and zoom stay) and shows on the way in; a popped-out window stays open and only key focus moves. An opened doc shows a hidden panel again.
- The Mac keeps the open doc, its Back list and the last text on this Mac, so the popup is back at once after a restart, also while the core is slow. The images are not kept: their alt text shows until the core answers. When the plugin stops, the doc stays under a strip with the reason and Restart.
- When the user opens a doc (`docs.open` from the app, or a link in the popup; never an agent or another plugin), the plugin publishes `docs.shown {workspace, path}`; the Mac records it as [recent](command-palette.md#recent-things) only when the user's own action caused it.
- For an agent, `docs.open` offers the file in the chat and Materials. The reply contains `path` and `note`. The user chooses where to open it. Selecting the session leaves the file closed. If Agents cannot confirm the offer, the command returns an error.
- A direct user call opens `docs.doc` through `client.open` on the requesting client. Explicit Agents replays target the local app. With no app available, direct client and CLI calls and Agents replays return `delivered: false` with a note. Other plugins receive an error.
- `docs.present {path, title?, session?}` (agent tool `docs_present`, non-destructive) checks the path like `docs.open` (same scope, kinds, size and errors, an `#anchor` is dropped), opens nothing and publishes `docs.presented`; the agents plugin turns it into a card under the agent's reply (see [agents](agents.md#docs-in-the-transcript)). It returns `{path, note?}`.
- **Done gates.** [Agents](agents.md#done-gates) can hold either call. On release, `docs.open` adds an unread offer. Agents replays `docs.present` to add a card without a waiting mark. Neither action takes focus. Only the agents plugin can set `gated` for a replay.
- A `#anchor` is split off a path only when the part before it is a doc (`a.md#intro`; `notes#1.md` stays a file name). The doc loads at that heading, or at the top when no element has that id; a live reload keeps the scroll position, also in an artifact and after the web process was restarted. A new `rev` with the same `html` draws nothing again.
- Actions on `docs.doc`: `openDoc` (value the path with an optional `#anchor`) answers with a push of the doc, or with a replace when it is the same doc at another anchor; on a phone a wiki page opens as `wiki.page`; `openFile` opens the file in the editor.
- When the open file is deleted or renamed away, the screen keeps its header and shows `File no longer exists` with the path as hint; it shows the doc again when the file comes back.

## Review in place

On the Mac a person selects a passage of a Markdown document, asks, and reads the answer under it. A read-only copy of the session behind the document answers, also while that session works or after it closed. An answer does not change the document. [Fix this](#a-change-from-the-page) asks the session itself to change it. A person can also keep [private notes](#notes-and-what-was-read) and mark the document as read. Words, sizes and keys: `design/features/review-in-place/rules.md`. People of the workspace can be asked in the same field: see [People](#people).

**Which documents.** `plugins/docs/review.go` puts `review {route, params: {path}, sum}` on the `document` of `docs.doc` for a `.md` or `.markdown` file, when the reader has `agent.prompt`. A page of the wiki, a stored copy of a Factory document and the document of a question have none. Without the field the page is as before. An embedded page, the iPhone and the iPad do not open it.

**Who owns what.**

| Part | Owns |
|---|---|
| `plugins/agents/internal/docthreads` (module docthreads) | Threads, messages, pictures, the state of the answer, what was read, the author of a document, the id of the copy. See [agents](agents.md#threads-of-a-document) |
| `ClubmateDocument/Web/review*.js` | The bubble, the fields, the card, the marks, where a passage is now, the order of the threads |
| `SDUI/DocumentReviewHost.swift` (`ReviewFeed`) | The second live screen, presses, refusals at their question |
| `SDUI/DocumentReviewDrafts.swift` (`ReviewBook`) | Drafts, sent questions that no frame confirmed yet, which thread is open. One book for a document and a person, shared by the panel and the own window |
| `SDUI/DocumentReviewPictures.swift`, `DocumentReviewShelf.swift` | Pictures of drafts as files on this Mac; upload, tiles, large view |
| `SDUI/DocumentReviewList.swift` | The count, the arrows and the list in the header |
| `ClubmateDocument/Web/review-edit.js` | The card of a change: its state, Before and After, its buttons |
| `SDUI/DocumentReviewHold.swift`, `ClubmateDocument/Web/review-compare.js` | Which version is on the screen; the line about a newer one, the comparison, Select new place |
| `ClubmateDocument/Web/review-blocks.js` | The order of the blocks and what differs between two versions, for the comparison and for the dots |
| `SDUI/DocumentReviewNotes.swift`, `ClubmateDocument/Web/review-notes.js` | The notes and Mark reviewed: the end of the list, and the row of a note and the dots on the page |
| `ClubmateDocument/Web/review-people.js`, `review-people.css` | The list of `@`, the names in a field, the words of the button, the line about what people will see, the rows of who was asked |

**Place.** A thread keeps the blocks, the offsets, the quote and up to 200 characters on each side, as the person saw them. The computer leads the place into the file as it is now and sends it with the thread (`now`: the version, the blocks, and which of the equal passages in them it is). `review-anchor.js` finds the words on the screen, in this order:

1. With the same `sum` and the same words at the offsets it takes the offsets.
2. With a `now` for the version on the screen it takes the passage that `now` counts out. When the number of equal passages differs, the words beside it decide.
3. Without both it looks for the quote. A quote that stood once in its own version (`once`) must stand once in the text, or once with its neighbours. A quote that stood more than once (`many`) needs its neighbours also when one is left. When the neighbours were the same too (`twin`), only the computer can tell.
4. Else nothing.

An old thread has no marks. The computer counts them from the version it kept; without that version the rule of `once` holds. So a thread says "Place changed" rather than stand at the same words of another passage. A text that a change removed has no words, and its mark goes with the border where it stood, also when a neighbour changes. Nothing of this is stored, so a file that goes back brings the thread back. A thread with no place shows its quote and "Place changed" and stays in the list. The card stands after the last selected paragraph, after the list item that has the last selected word (an item with a list in it counts as a whole), under a whole table or code block, and after the caption of a diagram. `sum` comes with the HTML, never with the threads: the two frames arrive at different times.

**Marks.** A mark stands 24 pt right of the text column. For a table or a diagram the edge is what it shows, not its box, which goes on to the edge of the page. With no room there the mark stands at the end of the last line, or right of the table on the line of the cell. Its width is measured with the number, which an open card hides, and the dot takes no width, so neither moves it. The bubble of a selection never covers a mark (`placeBubble`).

**Scrolling.** Next, previous and a pick in the list show the passage and the whole card, or the passage and the beginning of the card when both do not fit; what is in view already does not move. A press of a mark does not scroll. An arriving answer does not scroll either, so it can push the field out of the window: the first letter brings the whole field back with Ask.

**Typing.** `autocorrect`, `autocapitalize` and `spellcheck` of the field are off, so nothing but the person changes the words.

**Focus.** The page itself moves Tab through a card, since WebKit skips buttons when Keyboard navigation is off. The buttons are new with each frame, and `P.keepFocus` gives the focus back to the same one.

**A question.** The page shows it at once. The app stores it on this Mac with its thread id, message id and `digest` (SHA-256 of the text and of the pictures in order) before it leaves. It counts as arrived only when thread, message and digest match, in the reply or in a frame. A refusal brings words and pictures back to the field with the reason. After a cut line the first fresh frame decides, and a repeat has the same ids, so a question is never asked twice; the core refuses the same id with other content as `changed`. A draft belongs to its exact selection: only the same start and end open it again, and a phrase with the same start gets a field of its own.

**Live reload.** A new body takes the cards off and puts the same elements back, so a field keeps its text, cursor and undo. The open card, or else the first block in view, stays where it was. An arriving answer never scrolls, opens a card or takes the focus. While the mouse button is down nothing on the page moves (`P.steady`), so a click meets its target. During a review the new body does not come by itself: see [The version on the screen](#the-version-on-the-screen).

**Read.** An answer counts as read when its card is open and in view in the window that has the keys. Until then the mark and the header have a dot.

**Long answers** show six lines and "Show N more lines". An answer that came before the eyes of the person stays whole until the document opens again. Find opens the fold of its match.

**Pictures.** Paste, drop or the paperclip, up to 10 in a question, with or without text, with the upload, the 8 MB limit and the viewer of the chat. The page loads a sent picture through `clubmate-document:`, and the host asks the core for `blob:picture/<thread>/<sha256>`, which only the owner of the thread gets.

### A change from the page

"Fix this" stands beside "Ask" in the field of a question and of a reply, and under an answer. It sends the same draft the same way as a question, so a cut line and a repeat change nothing twice, and a refusal gives words and pictures back. "Ask" and "Save note" change no file, and only "Ask" is on Return.

The core decides the state, the words of a reason and the list of buttons (`edit.acts`); the page draws them in that order and decides none of it ([agents](agents.md#changes-from-a-thread)). Before and After are HTML of the core, drawn by the renderer of the document, and with more than 12 lines the rest is behind "Show N more lines". "N other places changed" counts what the author changed outside the passage. A change that waits for a look is "Check edit" in the margin, in the list and in the header; it is not in Needs you. "Looks good" ends that, and so does a later request in the same thread. After "Undo change" the card says "The change was undone", and the document has the old words again.

### The version on the screen

While the person reviews, `DocumentReviewHold` keeps the text on the screen and gives the page the newer version beside it. A review is a thread that is not resolved, a draft or a question on its way, or a note that is not sent. A line at the top edge says "Updated · N passages"; nothing else moves. "Compare", "Show change", "Looks good" and "Undo change" bring the new text, the first two with Before and After under each changed passage. "Undo change" brings it only after the computer said that the old text is in the file, only on the page of the press, and only when that page had the text that goes away; another change of the file comes with it. An undo that did not go leaves the page as it is. The passage in view, the selection, the cursor and the draft stay. Without a review the new text comes at once, and a page that opens again always has the newest text.

"View original" shows the version that a thread was asked on, for as long as the core keeps it; nothing on the page becomes the newest text by that. "Select new place" takes the next selection as the passage of the thread, and the request goes out again from there.

### Notes and what was read

**Notes.** "Save note" keeps the text for the person alone. The core says how many notes wait, who gets them and why they cannot go ([agents](agents.md#notes-and-read-marks)); the card and the end of the list show that before the press. "Send N notes" sends the id and the digest of each note that the client shows. When a note or the recipient is another one by then, the core refuses, the client shows the new state, and the person presses again. All notes go to the author as one message, and a second press sends none.

**Edit.** The field of a note is a draft on this Mac, with the pictures of the note in it. When another device saves other words, they stand above the field and the draft stays; "Save" then replaces them. When another device deletes the thread, the draft becomes a new field at the passage.

**Mark reviewed** keeps the sign of each block (`review-blocks.js`) and `sum` in the core. The page compares the signs with the blocks it shows now, so a dot stands only at a block whose words, checkbox, link or picture changed. Text that was removed has its dot at the block beside it. "Reviewed" stands in the list while nothing is different.

### People

`@` at the start of a word opens the list of the people of the workspace and the author; without people it says "No other people in this workspace." A picked name is one piece: it has the id of the person, one Backspace deletes it, and a change inside it makes it plain text. A name that is typed or pasted calls nobody. The field stays a `textarea`; a layer under it with the same text colours the names.

The button says who gets the question: "Ask", "Ask @dana", "Ask @dana and @sam", "Ask @dana and Claude", "Ask @dana +2". While the list is open, the buttons are off. With a person in the text "Fix this" goes away, and the line "They’ll see the passage, thread and all pictures, including old ones." stands over the buttons with the box "Include whole document", which is off. The names and the box are in the draft. A draft that comes back joined with other words, or after another version came on the screen, has the box off, and so does a field whose text was emptied. With the box on, the question is about the version on the screen, also when it is sent again after a lost connection. When that version cannot go, nothing is sent and the field says so. "Save note" stays: it keeps the words for the person alone and calls nobody.

The card lists the people with the time since the question and "Take back" for each. Access, the words and the states come from the plugin ([agents](agents.md#people-in-a-thread)).

**The guest** opens `agents.passage {thread}` from Needs you, in the panel or in its own window: the passage alone, or the copy of the version that they were given, with the card of the thread under it. The page is the same one, with `thread` in place of the path, so it has no list of threads, no selection bubble, no notes and no changes. "Later" (⌥⌘L) goes to the next question and closes the page after the last one; the question keeps waiting. A reply stays on the page. `@` says "Only the reviewer can invite people." After Resolve the card says "Resolved · Read only", and after the end of the access the page says "This conversation is no longer shared with you." and the pictures go from the screen.

"Ask a person" is not in the menu of a document that takes questions and has a known author: `@` does that there. Everywhere else it stays.

## Document of a question

`docs.asked {question}` shows the one document of a [question to a person](agents.md#questions-to-a-person) to the one who was asked and the one who asked, also when they have no right to see the work. The route takes no path: the plugin asks Agents for it (`agents.question-doc`) each time it draws, and decides nothing itself. The header says who asks and "Read only until you answer" (to the one who asked: "until they answer"). Links to other files, to wiki pages and to the web are plain text; a link to a heading of the same document works. Local pictures are not shown. After an answer, a take back or a return the open page changes to "The document is no longer available.", and a new request gets the same page.

On the Mac it opens in the document panel, on the phone as a page.

## Artifacts

An artifact is one self-contained `.html`/`.htm` file, for interactive reports and UI mockups; the `docs_open` description tells agents to write them this way. It opens through the same commands, popup, phone doc page and Back stack as a doc, and links between docs and artifacts work both ways.

- The plugin does not render it: the `document` node has `kind: artifact` and `html` is the file as is (bytes as a UTF-8 string). Same scope and 4 MiB limit as a doc; a `#anchor` is split off the same way.
- The client serves it from its own `clubmate-artifact://<random>/` origin, one per load, with a non-persistent data store, no script message handlers in the page's world (the page cannot reach the app) and this CSP header, which a `<meta>` in the page cannot loosen: `default-src 'none'; script-src 'unsafe-inline' 'unsafe-eval' blob: <cdn>; style-src 'unsafe-inline' <cdn>; font-src data: <cdn>; img-src data: blob: <cdn>; connect-src 'none'; frame-src 'none'; form-action 'none'; base-uri 'none'`, where `<cdn>` is `https://cdnjs.cloudflare.com https://cdn.jsdelivr.net https://unpkg.com https://esm.sh`.
- Navigation: a relative link resolves against the artifact's path and sends `openDoc` (the plugin checks scope); an `http(s)` link or `window.open` never leaves the page — a script can fake a click, so opening it outside would let the page send data out in the URL; everything else, including a script setting `location`, is cancelled.
- Theme: the app's `--bg --text --muted --accent --border --code-bg --success --warning --danger --font --code-font --size --dark` are set on `:root` at document start. `--code-font` (and `--font` while the Mac's interface font follows an unset terminal font) starts with JetBrains Mono, which the app bundles: `document.css` loads it with `@font-face` from `clubmate-document://bundle/JetBrainsMono.ttf` (`font-src 'self'`), and a diagram waits for it before mermaid measures. `document.css` also declares the bundled Atkinson Hyperlegible Next and Mono (variable, `font-weight: 200 800`, regular and italic). While the interface font is another family, `--font` lists it, then Settings › Text and layout › Fallback (when set and installed), then JetBrains Mono, then the generic family, so letters the family lacks (Cyrillic in Atkinson) come from the fallback. An artifact runs on its own origin without these faces, so its `var(--code-font)` falls back to `ui-monospace`.
- A change to the file bumps `rev` like a doc and reloads the page: it comes back at the same scroll position (`place.js`, in an isolated world; a scroll inside an element of the page is not kept), and all other page state is lost.
- Not supported: sibling files (its own css/js/images next to it), `size: fit`, editing.
- The only things the client adds to an artifact are the theme `<style>` and viewport at document start, and find (§ Find) and the scroll position (`place.js`), which live in an isolated world.

## Zoom

- Diagrams: clicking a mermaid diagram in a Markdown doc on the Mac, or tapping one on the phone where the host passes no `onEnlarge` (a doc inside a scroll), enlarges it over the page (`document.js`): it fits the view, drag pans, wheel scrolls, ⌘/⌃+wheel or pinch zooms (×0.1…10), the − + Fit ✕ buttons and the keys + (=), -, 0 and Esc do the same. A live reload closes it.
- Diagrams and figures, iPhone and iPad: a host that passes `DocumentWebView(onEnlarge:)` (the doc page, an SDUI page and the ask doc page) sets `DocumentTheme.nativeZoom` (html class `native-zoom`); the page then puts the figure in the hidden lightbox stage and posts `{type: "lightbox", open: true, figure: {title, comment}}`. The controller hands a `DocumentFigure` (title, comment; `image` still nil) to the app at once, so the page is pushed before anything changes on the doc, and keeps only a weak reference to it: the host must hold the figure while its page shows (the three hosts keep it in the `@State` that drives `navigationDestination(item:)`), and a figure no one holds 0.45 s later takes no snapshot and stays without an image. Then 0.45 s later, under the pushed page, resets the page zoom, shows and fits the stage (`lightbox.measure()`), snapshots it at 4× (`WebSnapshot`), closes the lightbox and sets the figure's image (or `failed`: the page says "Can't Show the Figure"). The app pushes `FigureScreen` (a spinner until the image is set): the title ("Figure 1 · diagram", "Diagram" in a Markdown doc), Comment (only when the doc takes comments: it pops and opens the comment band through `lightbox.comment()`), pinch and double tap zoom up to 4×, drag pans, a glass − + Fit bar at the bottom, and Back or the back swipe returns to the page. The answer bar and the page's ··· are not drawn over it. Not in `size: fit` docs (SDUI cards) and not in artifacts: the client never injects UI into an artifact (find's bar is native, over the page).
- Page, Mac: while the popup or its popped-out window shows a doc or artifact and has focus, ⌘= (⌘+), ⌘- and ⌘0 set the web view's `pageZoom` (×1.25 steps, 50…300%, reset to 100%) instead of the terminal font; the header shows the level as a ghost button (`125% ⌘0`) while it is not 100%, a click resets. Trackpad pinch magnifies the page (`allowsMagnification`, off while a diagram is enlarged so the pinch reaches it); ⌘0 resets that too. The level belongs to the popup: it stays across links, Back and pop-out, and resets when the popup closes. Nothing is persisted.
- Page, phone: pinch zooms a Markdown doc 1…4× (viewport `minimum-scale=1, maximum-scale=4`) and an artifact whatever its own viewport says (`ignoresViewportScaleLimits`); a `size: fit` doc does not zoom. Enlarging a diagram resets the page zoom first.

## Ask doc page

An ask doc (`DocumentKind.ask`, see [agents](agents.md#ask-doc)) is a page of the shared web view: `DocumentContent.html` is the static body of the agent's file and `DocumentContent.ask` is the state as one JSON string (`design/features/ask-doc/build.md` § 3). The page script `ask.js` and `ask.css` draw everything from the state with `textContent` only (title row, or with `DocumentTheme.nativeChrome` a plain title block that scrolls with the page while the app draws ··· and Find and runs a menu op through `window.clubmate.askMenu`; outline margin column at 990 px or wider, else the "In this doc" fold row, question blocks, remarks, comment bands, figure frames, the code excerpt frame, aside marks, the ··· menu, the Dismiss sheet, long-press and right-click menus) and read the body markup of build.md § 2.

- A new `ask` with the same body calls `window.clubmate.setAsk(json)`: no reload, no reset of an open field, its text, the focus, the block cursor or the scroll. A new `rev` of the body swaps it as in a Markdown doc and then sets the state again. `DocumentAsk.focus(target, urgent:)` calls `window.clubmate.askFocus` (the touch bar's Next, and its Send with open questions).
- Events go out as `{type: "ask", event}` on the `clubmate` handler; `DocumentWebView(onAsk:)` gets each event as a JSON string (sorted keys), unchanged, with the ops of build.md § 4. A mermaid error of an ask doc is an event `mermaidError {fig, message}`, once per figure and message.
- The theme decides two things for this page: `dock` (the Mac: the footer is in the page and "Open in editor" shows, when the user chose one) and `bottom` (a bottom inset in px for the native bar on touch, which has no footer in the page).
- Charts are drawn from `data-chart` as SVG at the column width and again on resize; a diagram scales down until its text is 8 px, a drawing's SVG text without its own `font-family` is in the system sans font (the one an agent sizes its boxes for), a figure body is at most 400 px high. A click or ↩ enlarges any figure in the diagram view, with Comment; on the iPhone and iPad a tap pushes the native figure screen (§ Zoom). Keys: `docs/shortcuts.md` § Ask doc page.

## Find

- Mac: ⌘F while the popup (or its popped-out window) shows a doc or artifact and has focus opens a find bar at the top right of the page (`DocumentNodeView`): a field, the count (`3/12`, `3/1000+` past 1000 matches, `No results`), previous, next and close. Typing searches at once; ↩, ↓ or ⌘G go to the next match, ⇧↩, ↑ or ⇧⌘G to the previous, wrapping; Esc (or ✕) closes the bar and gives focus back to the page, a second Esc closes the popup. ⌘F again focuses the field with the query selected. The bar and its query stay across links and Back and are cleared when the popup closes. The popup's chrome has a Find button (magnifying glass, ⌘F) beside Pop out while it shows a doc. The main area has the same bar (its own query, `WorkspaceSession.mainFind`) when it shows a page `document` (not `size: fit`; `hasPageDocument`) and no popup is open over it: a wiki page or its History diff. ⌘G, ⇧⌘G, ⇧↩ and Esc work only while focus is in the main area or the bar (a field elsewhere, such as the sidebar's search or the chat composer, keeps them); Esc closes the bar and gives focus back to the main area (with no bar open, Esc keeps the section's own meaning), and switching sections clears it. The agent browser's handoff window has the same bar over its page ([browser.md](browser.md) § Handoff). Not in `size: fit` docs.
- The search (`ClubmateDocument/Web/find.js`) runs in WebKit's isolated `defaultClient` world for both kinds, so an artifact's own scripts can neither see nor call it (they share only the DOM). It matches case-insensitively across inline elements (`al<b>ph</b>a`) but not across blocks, skips hidden elements, `script`/`style` and diagram SVG text, and starts at the first match in view. All matches are painted with the CSS Custom Highlight API in `--warning` at 30%, the current one in solid `--warning`; the page's DOM is not changed apart from one `<style id="clubmate-find">`. A live reload (or an artifact changing its own DOM, picked up on the next step) searches again and keeps the current match number where it can.
- Phone: the doc page's toolbar has Find (magnifying glass), or its ··· menu has Find in Page while Back is a chip (§ Phone); it opens WebKit's system find navigator (`UIFindInteraction`), the same as ⌘F on an iPad keyboard. The page scrolls to the match also when the large title folds on the way.

## Live reload

While a workspace has a `docs` screen open or a doc read by `docs.read` (the last 16 read paths), the plugin holds an `fs.watch` on it. A change to a watched path re-renders at most every 200 ms: the first change starts the window, later ones within it are folded into one render. Then the plugin reads the file: a path whose bytes are the same is left alone, since macOS reports "read everything again" (an overflow) for every open doc during a build or a test run. An undo of a change from a thread draws the document at once in the same way, also where nothing is watched. For a changed path, or one that cannot be read, the re-render bumps the path's `rev`, draws the open `docs.doc` screens again and publishes `docs.changed`. The watch is dropped when the last screen closes and no read path is left. `fs.watch` covers each folder's path and selected worktree only, so a doc under uploads or in another (not selected) worktree outside the folder opens but does not reload.

## Bus

| Topic | Payload | When |
|---|---|---|
| `docs.changed` | `{workspace, path, rev}` | a watched path re-rendered, or an undo wrote an open document |
| `docs.opened` | `{workspace, session, path}` | After delivery of a direct open with the Agents replay flag. Offering a file and releasing a hold do not publish this event. |
| `docs.presented` | `{workspace, session, path, title?}` | `docs.present` |

`docs.changed` and `docs.opened` are forwarded to paired phones by `remote` (see [remote](remote.md)); `docs.presented` is not, the phone sees its card in the transcript.

## Entry points

- **Materials** in the session header. Choose a waiting file under **Needs you** or reopen it under **Documents**.
- a doc card under an agent message (Mac and phone, see [agents](agents.md#docs-in-the-transcript))
- Open Doc (⇧⌘D or the command palette, Mac): a fuzzy picker over `docs.list` in the plugin's order (agent docs first; `sparkles` for an agent doc, `chart.bar.doc.horizontal` for an artifact, `doc.richtext` for Markdown), filtered on `rel` in the client; ↩ runs `docs.open {path}`. The list is read once per opening.
- Open on a transcript card or tool row whose entry has `doc` (Mac and phone, see [agents](agents.md#docs-in-the-transcript))
- a link or `path` code span in an agent message that the plugin resolved into the entry's `docLinks` (Mac and phone, see [agents](agents.md#docs-in-the-transcript))

Opening an offer clears its waiting mark for the file across the workspace. Other windows keep their current pages.

## Phone

The Companion opens a doc as a page pushed on the current tab's stack (the route `docs.doc {path}`, drawn by `ScreenPage`), never as a cover. Online, the Docs plugin checks each link and can redirect it to a Wiki page. Offline, the phone uses the absolute path from the rendered link and keeps the source computer and workspace.

A saved destination opens with the time of its copy. Links to different headings use the most recent copy of the same file with the same computer, workspace and other parameters. Only the anchor can differ. The reader applies the requested anchor or starts at the top for a plain link. A copy from another anchor supplies no revision for the new subscription. A missing page offers **Try Again** and loads on reconnect while still open. Back returns to the source and cancels that wait. It draws the HTML with the shared `ClubmateDocument` web view in the system theme: in regular width on the phone 680 pt wide, on the iPad the prose takes min(780, detail − 56) pt and has no margin column (the title and the line under it are drawn on the prose's left edge, as on a wiki page, see [SDUI](sdui-protocol.md) `document`). Its Back control follows the chip rule (`design/features/device-ux/rules.md` § Navigation: the origin's title as a chip when Back leaves a section, the plain chevron from one doc to another) and its line under the title reads "File · <name>", the name of the file with no folder. A `clubmate-doc:` link to another file pushes another doc page; one into the same file only moves to its `#anchor`. Find opens the system find navigator (§ Find), `http(s)` opens in Safari, `clubmate-file:` shows "Open Docs on ‹computer› to open this file." A change of the file comes as a new `rev` of the screen and swaps the body in place. A doc that is gone shows "Not Found"; one that the phone never opened shows "Page Not Saved on This iPhone" while the Mac is offline, and loads by itself when the Mac is back. In a plugin screen on the phone an `openDoc` event (a doc link, a doc card's Open) pushes this page too, so the Mac's popup never opens from the phone. A guest sees the name of a document and not its path, and has no Copy Path. A document that a Factory card kept shows its name without the date of the copy.

The phone has no separate Docs section. Use **Materials** in the session toolbar. The list opens as a sheet in compact width and a popover in regular width. A dot on the button marks waiting items. Each nonempty section shows its count. Hold a document and choose **Show in chat** to find its card, including a card on a turn without text.
