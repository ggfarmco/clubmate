# Docs viewer

The `docs` plugin (`plugins/docs`) shows a Markdown or mermaid file rendered, or an HTML page (an artifact, see § Artifacts) running with JS, in a popup over the workspace on the Mac, and gives the phone the same HTML over remote. It renders with `pkg/docrender` (GFM, footnotes, highlighted code, mermaid fences as `pre.mermaid`, local images inlined) into a `document` node; the clients only draw it.

## Commands

| Command | Args | Agent | Remote | Result |
|---|---|---|---|---|
| `docs.open` | `{path, session?, gated?, from?}` (`path` may end in `#anchor`) | yes (MCP `docs_open`) | no | `{path, note?}`; shows the doc in the workspace's popup and focuses it |
| `docs.read` | `{path}` | no | yes | `{path, title, html, rev, kind}` |
| `docs.list` | `{session?, ifNoneMatch?, since?}` | no | yes | `{docs: [{path, rel, kind, modified, agent}], truncated, etag}`, or `{unchanged: true, etag}`, or with `since` `{docs, removed, order?, cursor, delta, truncated}`; see § Docs list |
| `docs.names` (hidden) | none | no | no | `{items}`: the docs of `docs.list` with no limit of 2000, for [⌘K](command-palette.md#names) |
| `docs.close` | none | no | no | renders the popup `empty` |

- A relative `path` in `docs.open` is resolved against the worktree of `session` (default the calling agent session, from `agents.sessions` field `worktree`), else the workspace's first folder (home, never a switched worktree). In `docs.read` it is resolved against that folder.
- A `path` that does not exist inside the worktree of an agent session (`agents.sessions` field `worktree`, closed sessions too; the longest one that holds it) at `<repo>/.worktrees/<branch>/<subdir>` (`<subdir>` is the workspace folder's path in its repo, empty for the repo root), when that worktree is gone (no `.git` in `.worktrees/<branch>`), opens the same relative path in the workspace folder of the main checkout when that file is there; the path is compared with symlinks resolved: a doc card of a child whose branch landed and whose worktree was removed opens the landed copy. This holds for `docs.open`, `docs.present`, `docs.read`, a link followed in the popup and the popup's Back. While the worktree is there, or with no session for it, a missing file stays `not found`.
- `path` in a result is absolute with symlinks resolved; `title` is the first `# heading` (an artifact's `<title>`), else the file name without extension; `kind` is `markdown` or `artifact`.
- Errors are exactly `not in workspace`, `not a document`, `too large` and `not found`.

## Docs list

`docs.list` decides which docs a list shows and in what order; the Mac picker and the phone show it as returned.

- First the docs agent sessions wrote (`agents.docs`, see [agents](agents.md#docs-in-the-transcript)), newest first, with `agent: true`. Then, without `session`, every other doc of each folder's own checkout (home) that git does not ignore (`git ls-files -co --exclude-standard`; a folder outside git is walked, skipping dot dirs, `node_modules` and the home dir's children, like `search.files`; a file inside another folder of the workspace is listed under that one only), sorted by `rel`.
- With `session`: only that session's docs.
- Only files that exist, are docs (`pkg/docext`) and are in scope (§ Scope) are listed, each once; a doc an agent wrote and deleted is gone.
- `path` is absolute with symlinks resolved; `rel` is relative to its folder's path, prefixed with the folder's name when the workspace has several (like `search.files`), else the absolute path (uploads, another worktree outside the folder); `kind` is `markdown` or `artifact`; `modified` is the file's mtime in RFC 3339 (UTC, seconds).
- At most 2000 docs; `truncated` is true when more exist.
- `etag` is a hash of `docs` and `truncated`. A call with `ifNoneMatch` equal to the list's etag gets only `{unchanged: true, etag}`; the phone sends the etag of the list it keeps, so an unchanged list costs a few bytes.
- `since` returns `{docs, removed, order?, cursor, delta, truncated}` instead (`ifNoneMatch` is then ignored): `since=""` gives every doc and a `cursor`; an earlier `cursor` gives only the docs whose row changed after it (`delta: true`), the `removed` paths, and `order` (every path in list order) only when the order changed. Each call hashes every row against the last call's (`plugins/internal/delta`), so a doc's `modified` changing makes it changed. The workspace list's counter lives in the plugin's storage (`delta/docs/<workspace>/…`, one key per doc, so the first call after an upgrade writes up to 2000 keys) and survives restarts; a list with `session` keeps its own counter in memory, so after a restart its first `since` call gives everything. A cursor from another epoch, above the head or older than the 256 removals kept gives everything again without `delta`.

## From nvim

`,mp` or `:ClubmateDocOpen` in the bundled nvim sends the event `docOpen` with the buffer's path to editor-nvim, which runs `docs.open {path}` in its workspace. Only a buffer whose name ends in `.md`, `.markdown`, `.mmd`, `.html` or `.htm` (any case) sends it; any other or an unnamed buffer shows `Not a Markdown, mermaid or HTML file` in nvim. The buffer is not saved first: the viewer shows the file on disk. A failed `docs.open` shows as `open failed` in the editor status, like a failed open.

## Scope

A path is allowed when, symlinks resolved, it is inside one of the workspace's folders (its path or selected worktree), the same folder in any other worktree of its repo (`git worktree list`), or the uploads dir of one of the workspace's agent sessions (`<state>/plugin-data/agents/uploads/<session>`, sessions as `agents.sessions` lists them; another workspace's upload is out of scope). The project wiki of each of the workspace's folders (`~/.clubmate/wiki/<project>`, see [wiki.md](wiki.md)) is in scope too, its `.agents/` notes included; another project's wiki is not. Anything else is `not in workspace`, including a symlink inside a repo that points out of it. Only `.md`, `.markdown`, `.mmd`, `.html` and `.htm` open (`not a document`, also for a directory, a FIFO, a socket or a device, which are never read; the rule is `pkg/docext`); a file over 4 MiB is `too large`. Git-ignored files are allowed. Links and images inside a doc go through the same check: an out-of-scope link shows as plain text, an image as its alt text.

**A document of another person's board.** The Factory keeps the documents of a board that this Mac only watches in `<state>/plugin-data/factory/shared/<server>/<board>/`. That folder is in no workspace's scope: `docs.read`, `docs.present`, `docs.list`, an agent and a workspace's own doc get `not in workspace`. Only `docs.open {path, from}` from the Factory opens a file there, `from` names the board ("Nori’s board"; anyone else who sets it gets `invalid_params`) and the header shows "From Nori’s board". Until another doc opens, links, images and Back reach only files of the same board's folder, and `openFile` is refused.

## Links

- an in-scope `.md`/`.markdown`/`.mmd`/`.html`/`.htm` → `clubmate-doc:<abs path>[#anchor]`; clicking it sends `openDoc` on `docs.popup`
- another in-scope file → `clubmate-file:<abs path>`; clicking it sends `openFile`, which runs `editor.open {path}`
- `http(s)` is kept and opens outside the app; `#anchor` scrolls in place; anything else is plain text

Images: `png jpg jpeg gif webp svg` whose first bytes match the type, at most 2 MiB each and 8 MiB per doc; above that the alt text and `image too large`.

## Popup

The plugin declares section `docs` with `rail: false` and slot `popup`, so it has no dock slot and only `docs.popup` shows.

- The tree is a vertical `stack` of a `header` (the file name, since the doc's own `# heading` is the first line of the page; a ghost icon-only `button` id `back`, action `back`, icon `chevron.left`, only while the back stack has more than one doc) and a `document` id `doc` (`path`, `rev`, `size: fill`, `anchor` when the doc was opened at one, `kind: artifact` for an artifact).
- Esc and ⌘W close the popup while it has focus (also in its popped-out window); ⌘W does not reach the terminal or window under it. While a diagram is enlarged (§ Zoom), Esc closes only the diagram.
- ⇧⌘J (Switch Popup Focus) leaves the popup for where focus was before it and comes back: the panel hides on the way out (the plugin is not told; doc, Back stack and zoom stay) and shows on the way in; a popped-out window stays open and only key focus moves. A `ui.focus` on `docs.popup` (every `docs.open`) shows a hidden panel again; a `close` while it is hidden returns no focus.
- When the user opens a doc (`docs.open` from the app, or a link in the popup; never an agent or another plugin), the plugin publishes `docs.shown {workspace, path}`; the Mac records it as [recent](command-palette.md#recent-things) only when the user's own action caused it.
- `docs.open` replaces the back stack with the doc and calls `ui.focus` on `docs.popup`. From an agent it also publishes `docs.opened`.
- `docs.present {path, title?, session?}` (agent tool `docs_present`, non-destructive) checks the path like `docs.open` (same scope, kinds, size and errors, an `#anchor` is dropped), opens nothing and publishes `docs.presented`; the agents plugin turns it into a card under the agent's reply (see [agents](agents.md#docs-in-the-transcript)). It returns `{path, note?}`.
- **Done gates.** An agent's `docs.open` or `docs.present` first checks the path, then asks `agents.doc-gate {session, for, path, mode, title?}` about the calling session (`for` is the session the call named); when the caller's turn may be held by a Done gate it shows and publishes nothing and returns `note: "queued: shown when this turn is reviewed"`, and the agents plugin runs the call again once the turn ends not held, its gate releases it or the agent asks the user a question (see [agents](agents.md#done-gates)). That replay passes `gated: false`, which only the agents plugin may set (anyone else gets `invalid_params`): it is never queued and `docs.open` publishes `docs.opened` as for an agent. If the agents plugin can't answer, the doc shows at once.
- **Session without the keys.** An agent's `docs.open` whose calling session's pane on the Mac does not have the keys, or whose composer has text (`ui.screen` `keys` and `typing`), shows nothing: `agents.doc-gate` answers `{queued: true, unseen: true}`, the call returns `note: "queued: opens when the user selects your session"`, and the agents plugin runs it again (`gated: false`) when the user selects that session (see [agents](agents.md#done-gates)). `docs.present` never waits for the selection.
- A `#anchor` is split off a path only when the part before it is a doc (`a.md#intro`; `notes#1.md` stays a file name). Each back stack entry keeps its anchor: the doc loads at that heading, or at the top when no element has that id; a live reload keeps the scroll position.
- Events on `docs.popup`: `openDoc` (value the path with an optional `#anchor`) pushes the doc, or for the doc already on top only moves to the anchor, `back` pops, `close` clears the stack and renders `empty`; `openFile` opens the file in the editor.
- When the open file is deleted or renamed away, the popup keeps its header and shows `File no longer exists` with the path as hint; it shows the doc again when the file comes back.

## Artifacts

An artifact is one self-contained `.html`/`.htm` file, for interactive reports and UI mockups; the `docs_open` description tells agents to write them this way. It opens through the same commands, popup, phone doc page and Back stack as a doc, and links between docs and artifacts work both ways.

- The plugin does not render it: the `document` node has `kind: artifact` and `html` is the file as is (bytes as a UTF-8 string). Same scope and 4 MiB limit as a doc; a `#anchor` is split off the same way.
- The client serves it from its own `clubmate-artifact://<random>/` origin, one per load, with a non-persistent data store, no script message handlers (the page cannot reach the app) and this CSP header, which a `<meta>` in the page cannot loosen: `default-src 'none'; script-src 'unsafe-inline' 'unsafe-eval' blob: <cdn>; style-src 'unsafe-inline' <cdn>; font-src data: <cdn>; img-src data: blob: <cdn>; connect-src 'none'; frame-src 'none'; form-action 'none'; base-uri 'none'`, where `<cdn>` is `https://cdnjs.cloudflare.com https://cdn.jsdelivr.net https://unpkg.com https://esm.sh`.
- Navigation: a relative link resolves against the artifact's path and sends `openDoc` (the plugin checks scope); an `http(s)` link or `window.open` never leaves the page — a script can fake a click, so opening it outside would let the page send data out in the URL; everything else, including a script setting `location`, is cancelled.
- Theme: the app's `--bg --text --muted --accent --border --code-bg --success --warning --danger --font --code-font --size --dark` are set on `:root` at document start. `--code-font` (and `--font` while the Mac's interface font follows an unset terminal font) starts with JetBrains Mono, which the app bundles: `document.css` loads it with `@font-face` from `clubmate-document://bundle/JetBrainsMono.ttf` (`font-src 'self'`), and a diagram waits for it before mermaid measures. `document.css` also declares the bundled Atkinson Hyperlegible Next and Mono (variable, `font-weight: 200 800`, regular and italic). While the interface font is another family, `--font` lists it, then Settings › Text and layout › Fallback (when set and installed), then JetBrains Mono, then the generic family, so letters the family lacks (Cyrillic in Atkinson) come from the fallback. An artifact runs on its own origin without these faces, so its `var(--code-font)` falls back to `ui-monospace`.
- A change to the file bumps `rev` like a doc and reloads the page; page state is lost.
- Not supported: sibling files (its own css/js/images next to it), `size: fit`, editing.
- The only things the client adds to an artifact are the theme `<style>` and viewport at document start and find (§ Find), which lives in an isolated world.

## Zoom

- Diagrams: clicking a mermaid diagram in a Markdown doc on the Mac, or tapping one on the phone where the host passes no `onEnlarge` (a doc inside a scroll), enlarges it over the page (`document.js`): it fits the view, drag pans, wheel scrolls, ⌘/⌃+wheel or pinch zooms (×0.1…10), the − + Fit ✕ buttons and the keys + (=), -, 0 and Esc do the same. A live reload closes it.
- Diagrams and figures, iPhone and iPad: a host that passes `DocumentWebView(onEnlarge:)` (the doc page, an SDUI page and the ask doc page) sets `DocumentTheme.nativeZoom` (html class `native-zoom`); the page then puts the figure in the hidden lightbox stage and posts `{type: "lightbox", open: true, figure: {title, comment}}`. The controller hands a `DocumentFigure` (title, comment; `image` still nil) to the app at once, so the page is pushed before anything changes on the doc, and keeps only a weak reference to it: the host must hold the figure while its page shows (the three hosts keep it in the `@State` that drives `navigationDestination(item:)`), and a figure no one holds 0.45 s later takes no snapshot and stays without an image. Then 0.45 s later, under the pushed page, resets the page zoom, shows and fits the stage (`lightbox.measure()`), snapshots it at 4× (`WebSnapshot`), closes the lightbox and sets the figure's image (or `failed`: the page says "Can't Show the Figure"). The app pushes `FigureScreen` (a spinner until the image is set): the title ("Figure 1 · diagram", "Diagram" in a Markdown doc), Comment (only when the doc takes comments: it pops and opens the comment band through `lightbox.comment()`), pinch and double tap zoom up to 4×, drag pans, a glass − + Fit bar at the bottom, and Back or the back swipe returns to the page. The answer bar and the page's ··· are not drawn over it. Not in `size: fit` docs (SDUI cards) and not in artifacts: the client never injects UI into an artifact (find's bar is native, over the page).
- Page, Mac: while the popup or its popped-out window shows a doc or artifact and has focus, ⌘= (⌘+), ⌘- and ⌘0 set the web view's `pageZoom` (×1.25 steps, 50…300%, reset to 100%) instead of the terminal font; the header shows the level as a ghost button (`125% ⌘0`) while it is not 100%, a click resets. Trackpad pinch magnifies the page (`allowsMagnification`, off while a diagram is enlarged so the pinch reaches it); ⌘0 resets that too. The level belongs to the popup: it stays across links, Back and pop-out, and resets when the popup closes. Nothing is persisted.
- Page, phone: pinch zooms a Markdown doc 1…4× (viewport `minimum-scale=1, maximum-scale=4`) and an artifact whatever its own viewport says (`ignoresViewportScaleLimits`); a `size: fit` doc does not zoom. Enlarging a diagram resets the page zoom first.

## Ask doc page

An ask doc (`DocumentKind.ask`, see [agents](agents.md#ask-doc)) is a page of the shared web view: `DocumentContent.html` is the static body of the agent's file and `DocumentContent.ask` is the state as one JSON string (`design/features/ask-doc/build.md` § 3). The page script `ask.js` and `ask.css` draw everything from the state with `textContent` only (title row, or with `DocumentTheme.nativeChrome` a plain title block that scrolls with the page while the app draws ··· and Find and runs a menu op through `window.clubmate.askMenu`; outline margin column at 990 px or wider, else the "In this doc" fold row, question blocks, remarks, comment bands, figure frames, the code excerpt frame, aside marks, the ··· menu, the Dismiss sheet, long-press and right-click menus) and read the body markup of build.md § 2.

- A new `ask` with the same body calls `window.clubmate.setAsk(json)`: no reload, no reset of an open field, its text, the focus, the block cursor or the scroll. A new `rev` of the body swaps it as in a Markdown doc and then sets the state again. `DocumentAsk.focus(target, urgent:)` calls `window.clubmate.askFocus` (the touch bar's Next, and its Send with open questions).
- Events go out as `{type: "ask", event}` on the `clubmate` handler; `DocumentWebView(onAsk:)` gets each event as a JSON string (sorted keys), unchanged, with the ops of build.md § 4. A mermaid error of an ask doc is an event `mermaidError {fig, message}`, once per figure and message.
- The theme decides two things for this page: `dock` (the Mac: the footer is in the page and "Open in nvim" shows) and `bottom` (a bottom inset in px for the native bar on touch, which has no footer in the page).
- Charts are drawn from `data-chart` as SVG at the column width and again on resize; a diagram scales down until its text is 8 px, a drawing's SVG text without its own `font-family` is in the system sans font (the one an agent sizes its boxes for), a figure body is at most 400 px high. A click or ↩ enlarges any figure in the diagram view, with Comment; on the iPhone and iPad a tap pushes the native figure screen (§ Zoom). Keys: `docs/shortcuts.md` § Ask doc page.

## Find

- Mac: ⌘F while the popup (or its popped-out window) shows a doc or artifact and has focus opens a find bar at the top right of the page (`DocumentNodeView`): a field, the count (`3/12`, `3/1000+` past 1000 matches, `No results`), previous, next and close. Typing searches at once; ↩, ↓ or ⌘G go to the next match, ⇧↩, ↑ or ⇧⌘G to the previous, wrapping; Esc (or ✕) closes the bar and gives focus back to the page, a second Esc closes the popup. ⌘F again focuses the field with the query selected. The bar and its query stay across links and Back and are cleared when the popup closes. The popup's chrome has a Find button (magnifying glass, ⌘F) beside Pop out while it shows a doc. The main area has the same bar (its own query, `WorkspaceSession.mainFind`) when it shows a page `document` (not `size: fit`; `hasPageDocument`) and no popup is open over it: a wiki page or its History diff. ⌘G, ⇧⌘G, ⇧↩ and Esc work only while focus is in the main area or the bar (a field elsewhere, such as the sidebar's search or the chat composer, keeps them); Esc closes the bar and gives focus back to the main area (with no bar open, Esc keeps the section's own meaning), and switching sections clears it. The agent browser's handoff window has the same bar over its page ([browser.md](browser.md) § Handoff). Not in `size: fit` docs.
- The search (`ClubmateDocument/Web/find.js`) runs in WebKit's isolated `defaultClient` world for both kinds, so an artifact's own scripts can neither see nor call it (they share only the DOM). It matches case-insensitively across inline elements (`al<b>ph</b>a`) but not across blocks, skips hidden elements, `script`/`style` and diagram SVG text, and starts at the first match in view. All matches are painted with the CSS Custom Highlight API in `--warning` at 30%, the current one in solid `--warning`; the page's DOM is not changed apart from one `<style id="clubmate-find">`. A live reload (or an artifact changing its own DOM, picked up on the next step) searches again and keeps the current match number where it can.
- Phone: the doc page's toolbar has Find (magnifying glass), which opens WebKit's system find navigator (`UIFindInteraction`), the same as ⌘F on an iPad keyboard.

## Live reload

While a workspace has a doc open in the popup or read by `docs.read` (the last 16 read paths), the plugin holds an `fs.watch` on it. A change to a watched path re-renders at most every 200 ms: the first change starts the window, later ones within it are folded into one render. Each re-render bumps the path's `rev`, renders the popup when the path is on top and publishes `docs.changed`. The watch is dropped when the popup closes and no read path is left. `fs.watch` covers each folder's path and selected worktree only, so a doc under uploads or in another (not selected) worktree outside the folder opens but does not reload.

## Bus

| Topic | Payload | When |
|---|---|---|
| `docs.changed` | `{workspace, path, rev}` | a watched path re-rendered |
| `docs.opened` | `{workspace, session, path}` | `docs.open` from an agent, or its replay after a Done gate |
| `docs.presented` | `{workspace, session, path, title?}` | `docs.present` |

`docs.changed` and `docs.opened` are forwarded to paired phones by `remote` (see [remote](remote.md)); `docs.presented` is not, the phone sees its card in the transcript.

## Entry points

- an agent calls `docs_open`
- a doc card under an agent message (Mac and phone, see [agents](agents.md#docs-in-the-transcript))
- Open Doc… (⇧⌘D or the command palette, Mac): a fuzzy picker over `docs.list` in the plugin's order (agent docs first; `sparkles` for an agent doc, `chart.bar.doc.horizontal` for an artifact, `doc.richtext` for Markdown), filtered on `rel` in the client; ↩ runs `docs.open {path}`. The list is read once per opening.
- Open on a transcript card or tool row whose entry has `doc` (Mac and phone, see [agents](agents.md#docs-in-the-transcript))
- a link or `path` code span in an agent message that the plugin resolved into the entry's `docLinks` (Mac and phone, see [agents](agents.md#docs-in-the-transcript))
- on the phone, the "Opened <file name>" banner shown for `docs.opened` on that session's screen; a tap pushes the phone's doc page (§ Phone). The phone never mirrors `docs.popup`: opening or closing a doc on one device leaves the other as it is

## Phone

The Companion opens a doc as a page pushed on the current tab's stack (`Destination.doc(path, anchor)`, `DocPageView`), never as a cover. A link goes through `AppNavigation.openLink(path, anchor:, from:)`: with a Mac that offers `wiki.locate` it asks it first, and a wiki page (`{id, path, title}`) pushes the wiki page, anything else (`{}`, an error, an older Mac) pushes the doc page. The page reads the doc with `docs.read` and draws the HTML with the shared `ClubmateDocument` web view in the system theme: in regular width on the phone 680 pt wide, on the iPad the prose takes min(780, detail − 56) pt and has no margin column (the title and the line under it are drawn on the prose's left edge, as on a wiki page, see [SDUI](sdui-protocol.md) `document`). Its Back control follows the chip rule (`design/features/device-ux/rules.md` § Navigation: the origin's title as a chip when Back leaves a section, the plain chevron from one doc to another) and its line under the title reads "File · <path>". A `clubmate-doc:` link to another file pushes another doc page; one into the same file only moves to its `#anchor`. Find opens the system find navigator (§ Find), `http(s)` opens in Safari, `clubmate-file:` does nothing. A `docs.changed` for a page with a higher `rev` reads it again and swaps the body in place. A failed read shows the plugin's error (`not in workspace`, …) under the page, or in place of it when nothing is open yet. In a plugin screen on the phone an `openDoc` event (a doc link, a doc card's Open) pushes this page too and is not sent to the Mac, so the Mac's popup never opens from the phone.

The phone has no Docs section and no docs search. A session's ••• menu has a Docs submenu with `docs.list {session}` when that is not empty. Both lists load again on `docs.changed` and `agents.changed` (not kind `resolved`) for the workspace and when the Mac comes back online.
