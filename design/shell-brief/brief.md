# Mac shell: one sidebar + panes (brief, 5 Dec 2026)

Mac only. The iPhone and the iPad do not change; the Mac ↔ phone protocol does not change.

## The user's direction (5 Dec 2026)

The user stopped the "session windows" rounds (`design/session-windows-brief/`) and changed the question:

> "Maybe we must, like Rex, stop having separate screens for plugins. Maybe we need one sidebar where you simply open windows that hold a session, a terminal or nvim, and in these windows you can split. Then think how to organise this sidebar; we will probably have to drop the branch/worktree picker at the top, and think about pinning a screen or similar."

On the sidebar the user leans to **B: only what is open, plus pins** (not a tree of everything), but asks for several variants: "I do not know yet how it can look in the end."

## The model to draw

- **No sections.** Agents, Code, Backlog, Wiki, Graphs, Cron are not separate screens any more.
- **A window = one sidebar + an area of panes.** Panes split (horizontal, vertical, nested).
- **Pane types:** agent session (chat), terminal, nvim. Proposal to check: a plugin screen (Backlog, Wiki, a graph run, Cron) is also a pane type. SDUI v2 already makes a plugin screen a route with params, so any plugin screen can fill a pane.
- **No worktree picker at the top.** Each pane carries its worktree; the sidebar shows where each thing belongs.
- **Pins:** the user keeps chosen things in the sidebar.

## Constraints that stay

- nvim: one per worktree; it starts only by the user's own action; it shows in one pane at a time (a terminal has one size).
- A chat pane and an nvim pane of the same worktree in one window are linked as today: the chat sees the file open in that nvim and the current review.
- ⌘W closes the pane; nvim and the session keep running. ⇧⌘W closes the window.
- A session, run or doc the user did not start never moves the selection, the focus or opens a pane. Only the user's own action does.
- "Needs you" (a waiting question, a permission) is decided by the plugin and sent as a field; the Mac only shows it. It must be visible even when that session is not open.
- Glass: quiet, 80 % tint. Compact density by itself under 1000 pt.
- Design language: `design/language/` (Mate dark, Mate light), tokens `design/tokens/roles.json`. Rex reference: `design/session-windows-brief/rex-language.md`, shots in `design/session-windows-brief/rex/`.
- Keys in use: `docs/shortcuts.md`. A new key must be free there.

## Variants to draw (round 1)

Draw each at 1280 Mate dark, with the same content: 3 worktrees (main, feat/x, fix/y), 9 sessions (2 need you, 1 not open), 2 nvims, 1 terminal, Backlog open.

- **B1 · Open list (Rex).** Flat list of open panes + Pinned on top. Everything else through ⌘K.
- **B2 · Open, grouped by worktree.** The open panes under their worktree heading + Pinned. A worktree with nothing open has no row.
- **B3 · Open + attention.** B1 or B2, plus a short "Needs you" strip of sessions that wait for the user and are not open (one click opens them).
- **A · Tree of everything (for comparison).** Today's Agents tree as the sidebar, collapsed by default, with Pinned on top.

For each variant show:
1. How a waiting agent that is not open reaches the user.
2. How to open a new thing: a session, a terminal, the nvim of a worktree, a plugin screen, a new worktree.
3. Where Inbox, Land gates, graph runs, Backlog, Wiki, Cron and Settings live.
4. How the user sees the worktree of a pane without the top picker.
5. What pinning does and what stays after an app restart.
6. A window with 4 panes in splits (2 chats, 1 nvim, 1 terminal).

Then one board per variant at 800 Mate light, and one board that compares the four on the six points.

## Round 1: the user's rulings (5 Dec 2026)

Ask: `design/shell-brief/ask/round-1-ask.html`. Boards: `design/shell-brief/round-1.html`.

- **Variant B3** (open list + "Needs you" strip) is the base. The user's note: "I do not like the accent on Settings; they are almost never used. The dock idea (C) may be not so bad, but think what goes into it; maybe the workspace switcher goes there, so the header at the top goes away."
- **Screens as tabs:** a screen = panes shown together; a sidebar row is a screen; other screens stay open, not visible, with their splits.
- **New thing:** opens as a new screen; with ⌥ it opens as a split beside the focused pane.
- **Pin:** holds the whole screen with its splits.
- **Restart:** open screens come back. nvim starts again only on the focused screen; the others show "↩ Start".
- **Plugin screen is a pane type.** The plugin gives its smallest width.
- **Under 1000 pt:** the sidebar is a drawer (⌃⌘S); ⌘1…⌘9 go to pins, ⌘K to search.
- Accepted without a question: status line under the panes; pins and open screens are stored on this Mac only; ⌥⌘T new terminal, ⌥⌘P pin.

## Round 2: the user's rulings (5 Dec 2026)

The user (after round 2): "Then we can more or less keep the layout as it is: at the bottom there is the plugin picker, and the sidebars stay as they are. I would also simplify the bottom bar: on average there is no useful information on the left at all; the right side is fine." (Screenshot of today's status line: left "TYPE ● core 1 agent · 2 open", right "Awake ⌘/ keys ⌘K".)

Confirmed model (the user picked "Dock + sidebars + panes"):
- **Dock at the foot of the sidebar** picks a plugin (Agents, Backlog, Wiki, Graphs, Cron …). The sidebar above it shows that plugin's own tree, as today (Agents: the session tree by worktree; Backlog: its list; and so on).
- **The main area is the pane area** with screens as tabs and splits (round-1 rulings stay). A row of any sidebar opens a pane as a new screen; with ⌥ as a split.
- **The B3 list ("Needs you" strip + Pinned + Open) goes away** as the sidebar. Waiting sessions show in the Agents tree as today. Where the open screens and pins are shown is open for round 3.
- **Status line:** simplify the left part (today it holds nothing useful); keep the right part.
- Ask `design/shell-brief/ask/round-2-ask.html` (ask-4): its questions 1 (dock place) and 3 (row name of a mixed screen) are moot.

## Round 3: the user's rulings (5 Dec 2026)

Ask: `design/shell-brief/ask/round-3-ask.html` (ask-5). Boards: `design/shell-brief/round-3.html`.

- **Open screens and pins:** T, a tab strip above the panes. The user asks: "how do these tabs appear at all? what must I do to add one?" → explained in ask-6 (`ask/round-3b-ask.html`), with the preview-tab question.
- **⌥-click on a session already on another screen:** move it here as a split. The user: "focus is too complex. Fable must invent simple, clear focus rules that we will follow and that do not annoy the user; let it think well." → child `agt_fafe0e914307356a` writes `design/shell-brief/focus-rules.md`.
- **nvim and terminals in the dock:** the user asked for more detail → ask-6.
- **Dock set:** a default the user can change. The user: "the question is how to show everything that exists, and whether we need to; it is handy to hide what you rarely open." → proposal: everything by default, rarely used slots go to "⋯ More" at the end of the dock.
- **Chat–nvim link:** the user asked for more detail → ask-6.
- **Keys:** ⌥⌘1–9 pick dock slots; ⌃⌘↑/↓ walk the screen tabs; ⌃⌘1–9 go away.
- **"N need you" in the status line:** only while the sidebar is hidden. The user: "why are they not at the start of the sidebar?" → round 4 puts a "Needs you" block back at the top of the Agents sidebar (any worktree).
- **Next:** one more round (round 4), not the final set yet.

Ask-6 (`ask/round-3b-ask.html`) answers:
- **Tabs:** preview tab, as in VS Code. A click opens a thing in one preview tab (italic title); the next click replaces it. The tab becomes permanent when the user types in it, makes a split, pins it or double-clicks it.
- **nvim and terminals:** no dock slot. nvim opens by ⌥⌘E, "Open in nvim" or from a worktree row in Agents; a terminal by ⌥⌘T. A running nvim shows as a mark in the Agents tree.
- **Chat–nvim link:** only on one screen. Chips show only while the chat and the nvim are visible together.

## Focus rules: the user's rulings (5 Dec 2026)

Ask: `design/shell-brief/ask/focus-ask.html` (ask-7). Rules: `design/shell-brief/focus-rules.md` (Fable).

- **Rules 1–7 of `focus-rules.md` § 1 are accepted** as the base; its § 2 cases table is the check list.
- **No preview tab** (this replaces the ask-6 ruling): each open is its own tab; ⌘W gives focus back to where the user was. The user: "let us try it so, but expect that we may change this behaviour later; no setting is needed, we will just finish it later if needed."
- **An agent that asks for a review, a file, a terminal, ui_focus, a worktree switch or a browser handoff only offers it:** a card in its transcript with one key; the tool replies `offered`. No exception.
- **A doc that waited opens only on the user's key** (↩ on the card, or the "▤ doc" chip). A doc that opens at once does not take the keys while the composer has text.
- **Picking a plugin in the dock (click or ⌥⌘1…9) puts focus in its tree;** Esc gives it back to the pane.

## Round 4 → pivot to the agterm model (5 Dec 2026)

Round 4 boards: `design/shell-brief/round-4.html`; its ask (`ask/round-4-ask.html`, ask-1) is moot. The user, after round 4:

> "Maybe we do not make it complex and repeat the scheme of agterm? There you can have at most 1 vertical split, and with cmd+J you switch to a separate screen, a scratchpad, which has one screen. This would solve many design problems: we keep one screen with the session transcript, and through cmd+J switch to nvim + sidebar or something else as needed. I do not like the tab scheme you propose; it looks complex and not clear."

Rulings (AskUserQuestion, 5 Dec 2026):
- **No tabs, no pins.** The main screen is the selected session's transcript, with **at most one vertical split**.
- **The split can hold anything:** another session, a terminal, nvim, a plugin screen; the user's example is an aside (today's aside column is already this split).
- **⌘J toggles the session's scratch screen: the nvim of the session's worktree, with this session's chat as a column beside it.** Each session has its own pair; selecting another session and pressing ⌘J shows its pair. This is the "several nvim + agent pairs" goal.
- **⌘J goes to the scratch screen.** Today's ⌘J (Switch Popup Focus) moves to a free key; proposal ⇧⌘J (free in `docs/shortcuts.md`).
- Carry from earlier rounds: dock + the picked plugin's tree in the sidebar, the "Needs you" block at the top of the Agents sidebar, dock "⋯ More", the status line "N need you" while the sidebar is hidden, focus rules 1–7 (rule 3 reads: a click shows the thing on the main screen, ⌥ puts it into the split).

## Round 5: the user's rulings (5 Dec 2026)

Ask: `design/shell-brief/ask/round-5-ask.html` (ask-2). Boards: `design/shell-brief/round-5.html`.

- **Scratch screen (⌘J): the app sidebar is hidden.** nvim gets the width; ⌃⌘S shows the sidebar as a drawer; ⌘J goes back.
- **Terminals:** in the split of the screen in front (main: beside the transcript; scratch: in place of the chat column). A terminal belongs to the worktree; ⌥⌘T shows or hides it and starts one if none runs; ⇧⌥⌘T a second terminal.
- **⌘1…⌘9 pick dock slots** (shown slots only); ⌥⌘1…⌥⌘9 are not used.
- **Dock at 256 pt: 4 plugin slots**, the rest in "⋯ More".
- **The tree's "Needs you" chip and group go away;** the "Needs you" block at the top of the Agents sidebar shows at most 4 rows, then "N more".
- **Next: the final set.**
- Decided by me without a question (stated in the ask, no objection): two sessions of one worktree share one nvim, only the chat column changes; on the scratch screen a click on another session shows its pair; a plain click on a session in the split puts focus there; ⌘J with nvim in the main split moves nvim to the scratch screen (one thing, one place); ⌘W on the main pane: with a split, the split becomes the main pane, without one nothing happens, the session keeps running; a click on "N need you" opens a small list; the "start nvim" mark shows under the pointer and on a selected row.

## Fable review: the user's rulings (5 Dec 2026)

Review: `design/features/shell/review-fable.md`. Ask: `design/shell-brief/ask/review-ask.html` (ask-3). The user took Fable's pick on all six:
- A Backlog task, a Wiki page or a run page shows **in the main pane**, in place of the transcript; the session stays selected for ⌘J and ⌥⌘T.
- **⌘N starts in the selected session's worktree** (home when none); folder actions move to the worktree row's menu and ⌘K; the phone's "current" word becomes "home" (field kept).
- **"Needs you" block: today's order** (longest waiting first, from the plugin) **and the "Open" section**; no chips; the Mac and the phone show the same.
- **An aside, the Tour and the ask page are bound to the parent:** they hide when another session is selected and come back with it.
- **⌘J with the keys in the split's session shows that session's pair**; it becomes selected.
- **Toolbar and status items as Fable proposes:** the bell in the sidebar header (status line while the sidebar is hidden); mic, Pair iPhone and the status slot of the pane with the keys at the right of the status line; notes and which-key lines use the left part for 4 s.
- All other P0/P1/P2 fixes of the review go into the spec as Fable proposes (stated in the ask, no objection).
