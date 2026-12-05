# Session windows — brief for Claude Design

Status: draft from a talk with the user on 4–5 Dec 2026. Nothing is built. Round 1 is for directions, not for a final layout.

## Why

The user wants to work on more than one thing at a time in Code:

- review two branches at the same time, each with its own agent;
- leave the main review for a short task, then come back to the review in the state it was in.

Today the window shows one pair of "nvim + agent chat". To change the pair, the user switches the worktree in the title picker, and the pair of the old worktree goes off the screen.

## What the user decided

1. **A session can go to its own window.** Any agent session can be moved out into a separate macOS window. The window shows that session's chat and its nvim. Inspiration: Rex (the terminal by Superlogical), where a session can be put in its own window.
2. **Each session has its own nvim.** nvim becomes a part of the agent session, not a separate thing beside it. Two sessions in the same worktree each have an nvim process, with their own tabs, reviews and size.
3. **Plugins opt in.** The core lets a plugin say which of its views can go to a window. Agents does this first. Other plugins (lazygit, Wiki, Backlog) can do it later, if they want. The core does not make every view movable.
4. **Open for you:** what the Code section in the main window becomes (see Open questions, 1).

## What exists today (facts from the code)

- **Windows.** The Mac app can have more than one window (`client/Clubmate/App/WindowRouter.swift`). A window holds one or more workspaces and shows one of them. A workspace is in one window only ("Move to New Window" moves it). There is no window for a single session.
- **Code section.** It shows the nvim of the workspace's current worktree. editor-nvim runs one nvim per worktree (`ARCHITECTURE.md`, `docs/nvim-integration.md`). The current worktree is stored per workspace on the server (`workspace.worktree.set`), not per window.
- **Chat panel.** ⌘B opens the agents plugin's chat panel at the right of nvim (`docs/agents.md` § Chat panel, `plugins/agents/chat_panel.go`). It is one tree per workspace. Its context is the current worktree (`code:<root>`), the file open in nvim and the review tab. It remembers the picked session per worktree. A pick never moves the editor.
- **Reviews.** A review opens as a tab in the worktree's nvim, with the diffview fork's review panel inside nvim (`docs/nvim-integration.md` § Review changes). Two reviews in one worktree are two tabs of one nvim and share one chat.
- **Agents section.** A session's transcript, composer and header ("Review changes", "Open review" ⌘R).

## Rex, what we know

Rex (Superlogical, beta, macOS) keeps all state in a server; the app is a client that attaches to it. Its terms: a **session** is a group (usually one project), a **window** is a tab inside a session, a **block** is a pane. Each split is its own terminal, drawn as a native tab, split or OS window.

Moving things (Mac actions, from the Rex docs; most have no default key):
- **Move Tab to New Window** ("tear off, detach, pop out"): the thing the user likes. Also Move Tab to Previous / Next Session, Move Pane to New Tab, Move Pane to Tab…, Move Tab Backward / Forward (⌃⇧↑ / ⌃⇧↓).
- New Window ⇧⌘N, Close Window ⇧⌘W, ⌘W closes the focused pane, else the tab, else the window.
- Change Session ⌘K, Go to Anything ⌘P, Toggle Sidebar ⌘/, Navigate Back / Forward ⌥⌘[ / ⌥⌘] through any tab or session, Float Pane ⌥⌘↩, Zoom Pane ⇧⌘↩, Undo Close ⇧⌘T.
- The tab bar can be above, or a sidebar on the left or right: hosts ("This Mac", a remote Mac) with their sessions and tabs under them. A tab not in focus shows a spinner (working), a symbol (waiting) or a blue dot (blocked or unread).
- Closing the app keeps every session running; opening it reattaches. A setting decides whether closing the last tab of a session closes the session.

Not in any write-up: whether each window shows all sessions or only its own, drag between windows, one session in two windows at once.

**The user likes Rex's look** (`rex/user-glass-panes.png`, the user's own screenshot, 5 Dec 2026): glass layers. The window background is translucent. The sidebar, and each pane (the onboarding page, the Claude Code terminal), is a separate rounded card that floats on it, with a small gap between cards and its own thin title row (icon, title, split / zoom / close controls at the right). Take this as inspiration for how a session window and its chat + nvim panes look, inside the Mate palette.

**The user likes Rex's splits** (`rex/user-splits.png`, the user's own screenshot, 5 Dec 2026): one window holds three panes stacked top to bottom (a page and two terminals), each a glass card of its own with its title row and its split right / split down / float / zoom / close buttons. The sidebar lists the panes under their session. Propose how a session window (and the main window) can split into such cards: for example chat + nvim, or two sessions side by side, and what the split controls are.

Screenshots in `rex/` (from public reviews):
- `sidebar-agent-tabs-working.jpg`: the closest picture of what the user wants. Sidebar of sessions on the left, Claude Code in one pane and Neovim in the pane beside it, in one window.
- `split-claude-nvim.jpg`, `split-claude-codex.png`, `ui-tabs-splits.webp`: splits and tabs.
- `sidebar-left-hosts-sessions.jpg`, `first-window.jpg`, `remote-nvim.jpg`: the sidebar with hosts and sessions.
- `tab-blocked-blue-dot.jpg`, `tab-working-cleared.png`: activity marks on tabs.

Clubmate is already a server with clients (core + plugins, the Mac app), so the Rex model fits: a window only shows a session, and the session does not belong to the window.

## Constraints

- Mate palette and tokens only (`design/language/`, `cm.css`). No new colours.
- What a session means (needs you, running, asks) is decided in the agents plugin. A window shows those fields and does not decide them.
- A session the user did not start on this Mac (cron, trigger, graph node, phone, an agent) never opens a window, moves focus or changes the section. Only the user's own action does.
- **Mac only.** This is not about the iPhone or the iPad: they stay as they are (user ruling, 5 Dec 2026). Do not draw Companion boards. The change must not alter what the Companion reads, so store builds keep working.
- Two nvim processes in one worktree edit the same files. The design must show when a file changed in another nvim (editor-nvim already runs `checktime` and knows unsaved buffers) and what happens to unsaved buffers when a session window closes.
- Keys are not decided. Any key the design adds goes to `docs/shortcuts.md`.

## Open questions for you

1. **The main window's Code section.** Pick a direction:
   - (a) Code shows the nvim and chat of the session selected in Agents. A session window is the same pair, only separate. One model everywhere.
   - (b) Code stays as it is (the worktree's nvim + the chat panel). A session gets its own nvim only when it goes to a window. Two models.
   - (c) There is no Code section. A session in Agents opens as chat + nvim.
2. **The session window.** What is in it (chat, nvim, header, review panel), how chat and nvim share the width, and what it shows at 800 pt, the smallest window.
3. **Moving out and back.** How the user moves a session to a window (menu, key, drag from the tree), how it comes back to the main window, and what the main window shows for a session that is in another window.
4. **Finding windows.** How the user goes to the window of a session (the tree, the palette, a key, a "back" history like Rex's ⌥⌘[).
5. **Close.** Closing a session window does not stop the session. What tells the user this, and is there an "undo close" like Rex's ⌘⇧T?
6. **Other plugins.** How a plugin's movable view looks the same as a session window (title bar, chrome), so a later plugin needs no new design.

## Round 1 (at most 6 boards on page `r1`)

1. Mac 1280 Mate dark: the main window and one session window beside it, two reviews of two branches, each with its agent.
2. Mac 1280: the main window's Code section in directions (a), (b), (c). Pick one.
3. Mac 1280: moving a session out (the entry point) and the tree row of a session that is in a window.
4. Mac 800 Mate light: a session window at the smallest size.
5. A file changed in the other nvim, and closing a window with unsaved buffers.
6. Rules board: what can go to a window, open/close/return, keys (proposals).

## Round 2: the user's rulings on round 1 (5 Dec 2026)

**The model changed.** "Each session has its own nvim" (decision 2 above) is dropped. The user: "I do not want to keep an nvim for each open session, but start it only when it is needed; sometimes I want to go into nvim without a session; we need N running nvims, one per worktree."

The new model (confirmed by the user):
- **A window is a layout of cards.** Splits take any card, not only whole sessions (user: "any, yes, but think well how to do it right with worktrees").
- **Editor card** = the nvim of one worktree. One nvim per worktree, as today. It starts only by the user's own action (open an editor card, "Open in nvim", "Review changes"); an agent, cron or trigger never starts one. It runs until the user closes it. No limit, because nothing starts by itself. An editor card can be open with no session.
- **Chat card** = one agent session.
- **Later:** plugin cards (lazygit per worktree, a Wiki page).
- **One nvim shows in one card at a time** (a terminal has one size). Opening it in another card or window moves it there.
- **Worktree link:** a chat card and an editor card of the same worktree are linked as today (the chat sees the file open in that nvim and the current review). A chat of worktree B beside the nvim of worktree A shows its worktree label, as today.
- **Two reviews in one worktree** are two tabs of one nvim with two chat cards.
- **A session pick never moves the editor** (today's rule stays; the user is not sure it must change).

Kept from round 1: glass tint 80 % (quiet); ⌘W closes the focused session's cards, ⇧⌘W the window; compact density by itself under 1000 pt, a setting above; the 32 pt card header with the same grammar on every card.

**Open for round 2:**
1. How splits of any card work with worktrees: how the user sees which nvim and which chat belong together, what happens when a chat and an nvim of different worktrees sit side by side, how the user opens "the nvim of this chat's worktree" next to a chat in one step.
2. The sidebar (the user asks "what happens to the sidebar?"): in the main window and in other windows, in comfortable and compact density. Proposal to check: as today in the main window; hidden in other windows and shown by a key, as Rex's ⌘/.
3. The Code section of the main window under this model: a default layout (editor card of the current worktree + chat card), and how it differs from any other window.
4. Opening an editor card with no session, and closing an nvim (unsaved buffers).
5. Where the user moves a card to: a new window, an existing window, beside another card (menu, keys, drag).
