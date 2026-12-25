# Design

The repo is the source of truth for design. § How a design is made is the route for each change that the user sees.

Five areas:

- `system/`: the design system. `language/` and `companion/` hold the language boards and every screen board drawn up to 13 Nov 2026 (`source/*.dc.html`); `tokens/` the colour roles (`roles.json` is the source, `make colours` writes the rest); `assets/` the fonts, `cm.css`, `c.css` and icons the built pages use; `app-icon/` the icon layers; `check/` the nightly design check's inputs (prompt, fix list, capture notes, fake-agent script).
- `features/<slug>/`: one folder per decided feature, its source of truth: the chosen boards (`.dc.html`), `rules.md` (what was decided, keys, handoff), the page config (`index.json` or `boards.json`) and rejected directions under `rounds/`. Builders and the nightly check read these. `canvas-2026-11-16/` holds the 70 boards that lived only on the shared canvas before it was cut down to the language (the Agents section is its `AG-A-*` and `AG-Rules`).
- `screens/`: one passport per screen, what it has today (`screens/README.md`).
- `registry/catalog.json`: every screen, state and element that has a ready screenshot (§ Registry).
- `work/<slug>/`: a brief while a round with the designer is open (prompt, screenshots, round configs). It is deleted in the commit that exports the ruling to `features/<slug>/`; older briefs are in git history before the design cleanup of 8 Dec 2026.

Pictures are not kept in git: `design/.gitignore` drops PNG, JPG, WebP, `boards*.html`, `round-*.html` and `features/*/index.html`. `node scripts/design/boards-page/render.mjs <folder> [out.html]` builds one self-contained page of a folder's boards (with its `index.json` or `boards.json` when there is one, else every `.dc.html` in it) into `build/design/`; open it with `docs_open`. A picture that has no board (`features/keep-awake/1-status-bar.png`, `limit-share/A-final.jpg`, the onboarding shots) stays tracked; add a new one with `git add -f`.

The shared Claude Design project "Clubmate design" (the links to the canvases and chats are in the private notes, `design/canvases.md`) holds only the language: `Main`, `Layers`, `Principles`, `Tokens`, `Components`, `AgentNodes`, `Patterns`, `Drawn-Views`, `C-Language`, `C-Components`, `T-Themes`, `T-Nvim-Map`, `T-Nvim-Clubmate`. Never draw a feature on it.

## How a design is made

One route, on a Factory board and outside it:

1. **No yes needed**: a fix, or a pattern that another Clubmate screen already has, when nothing is removed or moved. Build it and name that screen in the commit or the notes.
2. **Yes needed first**: a new screen, a new pattern, or something removed or moved. The steps:
   1. A Claude designer writes or updates the passport of each screen the change touches, from the code, and a short brief: the user's words, what must change, where Clubmate already does the same job. It draws nothing.
   2. Astra (Codex) draws from the passport and the brief, on data as large as the real one.
   3. A Claude designer checks the page against the passport, the code and the other screens.
   4. The user approves the page. The yes covers what the page lists; what it does not list may not change in the code.
3. **The page** starts with at most 5 changes that the user will notice in daily work, each with before and after side by side. Folded under them: the full list (added, gone, moved, new pattern) and the table of the passport with stays, moved or gone for each row. A removed action and a new pattern always stand above the fold; when they do not fit in 5, the design is too large for one approval: split it.
4. **The developer** builds what the page lists and updates the passports in `screens/` in the same commit. QA compares the built screen with the approved frames; a difference that is not on the page goes back.

## Registry

The registry holds a ready screenshot of each screen, state and element of the Mac app, the iPhone and the iPad, so nobody starts the app to see how it looks today. The pictures are in `build/design-registry/` of the main checkout (not in git), `index.html` there shows them all with a search field. `scripts/design/registry.py` works from any worktree:

- `list [words]`: the id, state (`fresh`, `stale`, `wrong`, `missing`), device, theme and what the shot shows.
- `get <id>`: prints the path of the picture. Exit 4: the picture is there, but a file that it depends on changed since; the changed files are on stderr. Look at them: when the change does not touch what you need, use the picture, else refresh it.
- `refresh [ids]`: captures these shots again from the main checkout's `HEAD` (no ids: each one that is not fresh). It builds the app, so ask for all the ids you need in one call.
- `page`: writes `index.html` again.

A shot is fresh while no file of its row in `paths` (`design/registry/catalog.json`, first match wins) changed between its commit and the main checkout's `HEAD`. The nightly design check captures the shots that changed and publishes them; only shots of landed code go in. A shot of a branch does not belong there: take it from your own test app.

A new screen, state or element gets a row in `shots` (`screen` and `state` say what it shows), its files in `paths`, and a recipe: an iPhone or iPad shot needs only the launch arguments in `args`, a Mac shot a scene in `scripts/design/capture-mac.sh`. `board: true` marks a shot that the nightly check judges against a board of the same name.

## Working with Claude Design

Only when the user asks for Claude Design, or for a change of the language boards; every other design goes through § How a design is made. Talk to Claude Design through the Claude in Chrome extension; the canvas and its chat are one page, and every board on it is a live page, so the canvas must stay small.

1. **One canvas per feature.** Create a Design canvas "Clubmate · <feature>" (`Artifact publish type_url=<Design type> title=…`). Seed it with only what the feature touches: the language boards it needs (from `system/language/source/`, `system/companion/source/`) and real screenshots of today's screens from the registry (`scripts/design/registry.py get <id>`; capture only what it does not have), uploaded as assets. Not old screen mockups: the app is the truth for how a screen looks today.
2. **Rounds.** Each round is at most 6 boards on its own canvas page (`pages` in `canvas.json`); the canvas opens on the latest. Say so in the brief: "put this round on page `r<n>`, at most 6 boards, 1280 Mate dark + 640 Mate light + phone dark/light only where they differ".
3. **What the user sees.** One self-contained HTML file per round, `design/work/<feature>/round-<n>.html` (not committed), opened with `docs_open`: every board of the round as real HTML (not screenshots), directions side by side under A/B/C headings with the designer's one-line pitch each. Not the canvas, not PNGs. The user picks in an ask doc (`agents_ask_doc`), never on a question card with a path: one `<cm-board>` per direction (a page per direction built with `build.mjs` below, a config with that one board; never a raw `.dc.html`, which the plugin refuses because it draws as bare markup without the canvas), the designer's pitch in each option, the pick first. A designer child cannot ask in a doc: it ends its turn with the question, its pick and the paths, and the session the user talks to posts the doc and passes the answer back. The plugin declines a card that names an `.html` file once a turn (`docs/agents.md` § Question card as a doc). The docs viewer serves only that one file (any other URL is a 404, and its CSP allows inline styles, `data:` fonts and images, no iframes), so everything is inside it: `cm.css`, `c.css` and the boards' own `<style>` blocks inlined once in `<style>`, the fonts from `system/assets/` and any image as `data:` URIs, each board's markup inlined in the page (from the canvas's HTML export, or its `.dc.html` with the `support.js` line and `<x-dc>`/`<helmet>` wrappers dropped and `{{holes}}` filled with their defaults). Keep it under 4 MiB. `node scripts/design/boards-page/build.mjs <folder with the .dc.html files> design/system/assets <config.json> <out.html>` builds that page: it renders each board's template in headless Chrome to static HTML and inlines the CSS and fonts; the config names the title, intro lines and boards (`design/features/tab-model/index.json` is an example), plus `css`: stylesheets beside the boards a round adds as its own `/_blob/` asset (`design/features/ask-doc/boards.json`). No CSS `zoom` in a page or a board: iOS and iPadOS WebKit draw zoomed text with the full font size over the zoomed line height, so the lines overlap on the phone and the iPad (the Mac looks right). Scale a board with `transform: scale()` inside a box of fixed size; `build.mjs` does that and refuses a board that has `zoom`, and `node scripts/design/boards-page/unzoom.mjs <page.html>…` rewrites a page built before.
4. **Chrome.** One canvas tab at a time; close it after each exchange with the designer.
5. **After the pick.** Export the chosen boards to `features/<slug>/` (`.dc.html` via `Artifact read`, the page config `boards.json`, `rules.md`), rejected ones to `features/<slug>/rounds/`, and delete `work/<slug>/` in the same commit. The feature canvas is done after that; nothing goes back to the shared canvas.
6. **Language changes.** A feature that adds or changes a component, token or pattern updates the language boards on the shared canvas and `.claude/skills/clubmate-ui/references/design-language.md` (or `companion.md`) as a separate, named step.

`features/<slug>/` holds the agreed design of one feature and is its source of truth: the final boards (`.dc.html`, the rules board among them) and a `rules.md` with the decisions, states, tables and handoff written out. Build the feature from that copy, not from a brief.

## Reaching the project from Claude Code

The `Artifact` tool reads and writes the project. The interactive `claude` has it; agent sessions in Clubmate (Agent SDK) get it only with `CLAUDE_CODE_ARTIFACT=1`, e.g. `"env": {"CLAUDE_CODE_ARTIFACT": "1"}` in `.claude/settings.local.json`. The flag is undocumented and read from the checkout's own settings, so a worktree needs its own copy.

`/design-sync` and `DesignSync` are something else: they upload a React component library into a design-system project and don't see this one.

## Pulling boards

1. `Artifact list scope=files url=<canvas>`: the boards are `project/*.dc.html` plus `project/canvas.json`; `index.html`, `SKILL.md` and `artifact-type/*` belong to the Design type.
2. `Artifact read paths=[project/…]` saves them to the scratchpad. `cm.css` and `c.css` aren't files: each board links them as `/_blob/<id>` assets; read those ids (`Artifact read path=<id>`). A new canvas gets them with `Artifact publish asset=true from_url=<shared project> asset_ids=[…]` and the boards' `/_blob/` links rewritten to the copies.
3. Language boards go to `system/language/source/` (`C-*` to `system/companion/source/`), feature boards to `features/<slug>/`. `cmp` against what's there shows which changed.

## Sending screenshots for a check

`Artifact publish url=<canvas> asset=true file_paths=[…]` uploads up to 25 PNGs per call into the canvas's assets (`list scope=assets` shows them). Read the canvas in the same session first: a publish to an artifact the session hasn't read is refused. An asset keeps no file name, only `/_blob/<id>`: in the Design chat name each id with its board ("compare `/_blob/<id>` with Mac-AlwaysAllow"), and the chat reads it like an attached image.

## Nightly check

The "Nightly design check" cron job runs the `design-check` graph (`.clubmate/graphs/design-check.json`, `docs/agent-graphs.md` § Design check), whose nodes follow the `nightly-design-check` skill: it captures the screens whose UI changed (every board on Sundays), judges them against the repo boards with Claude Design's craft rules, fixes small token and copy drift, files the rest with tag `design-check` and leaves a request for the Design chat in `clubmate-notes/design-check/<date>.md`.
