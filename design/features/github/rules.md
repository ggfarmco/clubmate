# GitHub page brief

The visual side of github.com/ggfarmco/clubmate for the launch: the social preview, the README hero, the feature row pictures and the demo. Owner: the Designer of the launch team. The README text is the Marketer's; this file says what the README layout needs.

Canvas "Clubmate · GitHub": https://claude.ai/artifact/3d9BtGDVZjn9S17VZTpRjs (page Today = the page as it was on 2 Dec 2026, page r1 = round 1).

## Ruling (2 Dec 2026)

The user picked hero C for the social preview and the README hero ("C везде"), with the app in the dark theme on the Mac and on the phone. Phone pictures on GitHub and X are dark; the App Store set stays light. The demo is an animated SVG in the README, not a GIF. Short vertical videos (TikTok, Reels) are the Marketer's plan; the Designer gives their storyboard frames later.

Ruling of 3 Dec 2026, rows: only the hero and the social preview were fine, every row picture looked cut. A row shows one whole view and nothing is cropped or faded: a full Mac window (960×600 pt, so every Mac row is 16:10), or two whole phones in a bezel.

Ruling of 3 Dec 2026: the hero shows an ask doc on the agent's main screen and an aside beside it; the app font is Atkinson Hyperlegible Next; every session is in mode Auto ("Ask before edits" is out of use), so the agent waits on an ask doc, not on a permission request. The hero and demo captions use Atkinson too. The phone has no font setting yet (#1494), so its shots stay in SF.

## Files

| File | What |
|---|---|
| `.github/social-preview.png` | 2560×1280, full bleed, no corners. Hero C: the Mac shows the "Rate-limit notifications per workspace" session with its ask doc card ("Notification limits · 3 decisions", 2 of 3 answered) and an aside open beside it; the iPhone shows the same session and doc card. |
| `.github/hero.png` | The same art for the README: 1760×880, 24 px corners, 2 px `#404742` hairline, transparent outside. |
| `.github/demo.svg` | 16 s loop, 4 scenes, 1760×990, about 0.8 MB: an agent needs you → you answer on the phone → a land gate reviews the change → it lands in main. Real frames as JPEG inside the SVG, CSS keyframes and one SMIL progress bar, no script, no external file. |
| `.github/shots/*.png` | README rows with corners and hairline baked in: `agents`, `ask-doc`, `aside`, `backlog`, `cron`, `triggers`, `wiki`, `graph`, `gate` are whole Mac windows, 1920×1200 (960×600 pt at 2×); `phone` is two dark iPhones in a bezel (the agents list and the morning brief), 1760×1872. |
| `scripts/github-shots/shoot.sh` | One command makes all of the above from a real build (see below). |
| `scripts/github-shots/fakeagent.json` | The fake agent's script: the session texts, the ask doc call, the land and the review verdict. |
| `scripts/github-shots/ask-doc.html` | The ask doc the fake agent asks. |
| `scripts/github-shots/ocr.swift` | Prints the text of each picture (Vision); `compose.py` looks for local paths in it. |
| `scripts/github-shots/hero.html`, `scripts/github-shots/demo.html` | The layouts of the hero and of the demo frames; `scripts/github-shots/compose.py` renders them in headless Chrome. |
| `prompt.md`, `round-1.html`, `round-1.json`, `canvas/project/` | Round 1 with Claude Design. |

All pictures are real screenshots of a Debug build in Mate dark, 2×. Nothing in the app UI is drawn; only the phone bezel, corners and hairlines are added.

## README markup for the Marketer

Use this markup as it is. Keep every row picture at one width; GitHub gives images `max-width: 100%`, so on a phone a row shrinks to the column and nothing scrolls sideways. No tables.

Top of the page (the hero carries "Your workshop, set up your way.", so the text under it says what the app is and for whom, and does not repeat the line):

```html
<p align="center">
  <img src=".github/hero.png" width="880" alt="Clubmate on a Mac and on an iPhone: the same agent session asks three questions in a doc, with an aside open on the Mac">
</p>
```

Badges, then the demo:

```html
<p align="center">
  <img src=".github/demo.svg" width="880" alt="Demo: an agent needs you, you answer from the phone, a land gate reviews the change, and it lands in main">
</p>
```

Feature rows, one column, in this order:

```markdown
### Agents
<one sentence>

<img src=".github/shots/agents.png" width="506" alt="Agent sessions in the sidebar, one that needs you, and a running session with its plan">

### Your phone
<one sentence>

<img src=".github/shots/phone.png" width="506" alt="The Companion on the iPhone: the agents list with a session that needs you, and the morning brief">

### Ask docs
<one sentence>

<img src=".github/shots/ask-doc.png" width="506" alt="An ask doc: two answers picked, the third question open">

### Asides
<one sentence>

<img src=".github/shots/aside.png" width="506" alt="An aside forked from a passage of the morning brief, open as a page">

### Backlog
<one sentence>

<img src=".github/shots/backlog.png" width="506" alt="The backlog with a task in progress">

### Cron
<one sentence>

<img src=".github/shots/cron.png" width="506" alt="The Morning brief cron job starts an agent every day at 08:00">

### Triggers
<one sentence>

<img src=".github/shots/triggers.png" width="506" alt="A trigger: when a notification is posted, push it to the phone">

### Wiki
<one sentence>

<img src=".github/shots/wiki.png" width="506" alt="A wiki page the agents keep">

### Graphs
<one sentence>

<img src=".github/shots/graph.png" width="506" alt="A review loop graph run: the coder is done, the reviewer runs">

### Land gates
<one sentence>

<img src=".github/shots/gate.png" width="506" alt="A land gate: an Opus review approved a landing into main">
```

After this branch lands, the user uploads `.github/social-preview.png` again in Settings › General › Social preview (no API for it). The repo still shows the old file with "macOS 27".

## Make the pictures again

```sh
scripts/github-shots/shoot.sh                 # build start seed mac phone demo stop compose
python3 scripts/github-shots/compose.py rows  # only the README rows; hero, social preview and demo stay
scripts/github-shots/shoot.sh start seed mac  # or some steps; each step reads build/github-shots/state.env
```

What it does:

1. `build`: `make app` and `make companion`. In a fresh worktree, first copy the Ghostty artifacts from the main checkout (`client/GhosttyKit.xcframework`, `client/Clubmate/Resources/{ghostty,terminfo}`, `.ghostty-build-stamp`).
2. `start`: a scratch clone of this repo in `build/github-shots/ws/clubmate` (landings go there, never into this repo), the fake agent with `shots/fakeagent.json`, and a test instance in the dark appearance with `CLUBMATE_REMOTE_LISTEN=127.0.0.1:<free port>`, so the simulator can pair with it.
3. `seed`: a land gate (Opus review) on the clone, backlog, cron jobs, triggers, wiki pages, the review loop graph, and the sessions, all in mode Auto; "Rate-limit notifications per workspace" (finish mode merge) edits the code and waits on an ask doc. The test instance starts with `-interfaceFontFamily "Atkinson Hyperlegible Next"`.
4. `mac`: the Mac shots, with two ask doc answers picked, an aside on the morning brief (the aside row, as a full page) and an aside on the Rate-limit session (the hero, opened with ⌘]). Every row is the whole window at `ROW` (960×600 pt); the hero and demo shots stay 1280×800.
5. `phone`: three runs of `GitHubShotsUITests` (dark, 9:41), each pairs with the instance and presses Allow on the notification prompt. On `cm-gh-shots` (iPhone 18 Pro) it shoots the demo and hero inputs: the agents list, the session with its doc card and the open doc. Then the step deletes the Bump and Port cron sessions, so the list ends above the tab bar, and on `cm-gh-shots-row` (iPhone 18 Pro Max) it shoots the README row (`readme-phone-*`: the agents list and the morning brief). The last run, on the iPhone 18 Pro again, picks the third answer, sends the answers and shoots `phone-answered`.
6. `demo`: the answers prompt ("[Clubmate] Answers to …") lets the session go on (tests, commit, `git.land`); the review waits for `build/github-shots/go-verdict` so the Mac can be shot while it reviews, then approves, and the session lands into the clone's main.
7. `compose`: frames the rows and renders the hero and the demo into `.github/`.

Traps paid for:

- The gate's review prompt quotes the lander's first prompt, so a fake agent step that matches that text also runs in the reviewer. The lander's steps use `"prefix": true` (match only at the start of the prompt), a field added to the fake agent for this.
- An aside's first prompt block is Clubmate's framing ("You are an aside forked from this session to discuss the passage "…""), not the user's text; the fake agent tells two asides apart by the quoted passage.
- `agents.ask-doc` does not wait: the agent ends its turn, and Clubmate prompts it later with the answers. The steps after the doc match that prompt.
- Atkinson is wider than IBM Plex: the hero subtitle needs its own line break, or it runs under the phone.
- The step order is `start seed mac phone demo`, once each. `phone` deletes two sessions that `mac` shoots and answers the ask doc, so `mac` or `phone` after `phone` needs a new `start seed`; the script stops with "session … is gone".
- The gate view always shows the repo's full path beside its name, and the scratch clone lives under this worktree. `compose.py` (MASKS) paints over that path in the gate shots, and in the gate row, where the path wraps, `JOIN` closes the empty second line, so the pictures show no local path or user name. `compose` stops when a mask or `JOIN` row is not plain background, or when Vision OCR (`shots/ocr.swift`) finds a local path in a raw shot.
- After the ask doc row, the Rate-limit session opens on the doc again; the hero step goes back with ⌘[ before it opens the aside with ⌘]. Without it the hero and the demo get the doc page.
- By day the test instance comes out Mate light (`-AppleInterfaceStyle Dark` does not flip the app). For dark by day, put `if true { return true }` at the top of `GhosttyApp.systemIsDark`, run `make app`, revert the source, and shoot without the `build` step.
- Under 1100 pt the aside opens under the transcript, not beside it, and the transcript above is cut; the aside row is the aside as a full page (⇧⌘\).
- `git.land` needs `message`; a session in finish mode ask stops at "waits for the user's yes" after the approval.
- A window size change needs a second snapshot before the real one; an ask doc page at 800×640 drew a white band instead of its footer, so it is shot at 1280×800.
- Headless Chrome needs its own `--user-data-dir`, or it fails while your Chrome runs. Its screenshots do not run CSS animations; check the demo by seeking `document.getAnimations()` in a page that holds the SVG inline.

## Audit (2 Dec 2026) and what is done

1. Social preview said "macOS 27". Done: new art says "macOS 26 · iPhone & iPad Companion" and no "Claude Code today".
2. The custom social preview in the repo settings is the old file. Open: the user uploads the new one after the land.
3. On X (506×253) and Slack (360×180) the old card was a headline and noise. Done: hero C reads as "Mac app + iPhone app" at small size; the headline is 40 px.
4. The line was said three times on the first screen. Markup above says it once.
5. Dark images on GitHub light had no edge. Done: hairline and corners baked into every picture.
6. Rows had eight widths and thin strips. Done on 3 Dec: every Mac row is a whole 16:10 window.
7. The table scrolled sideways on a phone. Markup above has no table.
8. The phone row was the light App Store shot. Done: two dark screens.
9. `cron.png` showed an old date. Done: re-shot.

## Rules

- Social preview: full bleed 2560×1280, no corners. README hero: the same art, 24 px corners and a 2 px hairline.
- README rows: whole views, never a crop or a fade. Mac: the 960×600 pt window at 2×, 12 pt corners, 1 pt `#404742` hairline, transparent outside. A text must be readable with the picture 440 px wide, so the window stays small.
- Text under 9 px in the X card is texture, not text: the card relies on the headline and the shape.
