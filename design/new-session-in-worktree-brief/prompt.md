# Clubmate: start a session in another worktree without switching

Hi. This is a new question for Clubmate on this canvas. Draw on top of the boards here:

- Page `Today`: board `Main` holds three real test-app shots (30 Nov, 1280 Mate dark). Workspace "shop" has three worktrees: `main`, `feat/review-panel` (the current one) and `fix/invoice-rounding`, with two sessions in each. 1 · the Agents sidebar with its worktree groups; 2 · the branch button's field "branch…" open (New in worktree); 3 · the window title switcher "Switch worktree or branch" open.
- Page `Seed`: the agreed Agents design that is being built now: `Seed-Agents-1280-Mate` (+ as a split button, its ⌄ menu and New session with ›), `Seed-C-Phone` (phone New Session picks the agent before Send), `Seed-Rules` (the rules of that design).
- Page `Language`: `Principles`, `Patterns`, `Components`.

## 1. The problem, in the user's words

"I want a feature, lets say I'm in a worktree A and I have some sessions in main, to create a new session in main I need to switch to it first, but maybe I don't want to do it because I'm still reviewing changes from worktree A in nvim. We need a way to create a new session in a specific branch. Maybe by clicking + and opt or idk, let's give a designer this problem definition"

## 2. How it works today (from the code)

- A workspace has one current worktree (the switcher in the window title, shot 3). Switching it moves the whole workspace: terminals, the Code section's nvim and the review the user is reading.
- + and ⌘N in the Agents sidebar head start a session in the current worktree.
- The branch button "New in worktree…" opens a field "branch…" (shot 2) and makes a new branch and a new worktree `.worktrees/<branch>`. It cannot reuse a worktree that exists (git refuses a branch that is checked out).
- The Mac sidebar groups sessions by worktree; each group header shows the branch (shot 1). The rule is the workspace's home first, then the other worktrees by the start of their earliest session; in shot 1 the current worktree `feat/review-panel` is first. The phone and iPad show the same groups. A new session goes last in its worktree group. Rows that the user can see do not move while the pointer is over the sidebar (hold).
- The Code section's chat panel has its own New session, which starts in the panel's worktree.
- Phone New Session: the session starts on Send, in the workspace's current worktree; there is no worktree choice.
- The plugin can already start a session in an existing worktree of the workspace (an internal argument); only the UI and the public command argument are missing.
- Agreed, being built (page Seed): + becomes a split button; its ⌄ menu: New session ⌘N · New session with › ⌃⌘N (agent list) · New in worktree…. Phone: the New Session title "New session with Claude ⌄" picks the agent before Send. Your design must fit with this.

## 3. Questions

1. Entry points. Where does the user pick the worktree? Options: a + on hover of each worktree group header; ⌥-click on + (the user's idea); a "New session in ›" list in the + ⌄ menu; a worktree part in the empty new session ("in main ⌄", chosen before the first message, like the agent pick on the phone); a ⌘K command. Recommend one main path for the pointer and one for the keyboard.
2. Worktree or branch. Does the list show only worktrees that exist, or also branches with no worktree and "New branch…", so that one picker replaces "New in worktree…"? Which order (match the sidebar groups?), and what about detached worktrees and worktrees of other repos in the workspace?
3. With the agent pick. The user can also pick the agent ("New session with ›"). How do worktree and agent combine without a menu cascade of agent × worktree?
4. Keys. Propose a key for "new session in a picked worktree" and the keys in the list (type to filter, ↑ ↓, ↩, Esc). ⌘N, ⇧⌘N and ⌃⌘N are taken.
5. After the start. The new session is in another group than the one the user is in, and the workspace did not switch. How does the user see where it started? Does the selection go to the new session, and what does the window title show?
6. Phone and iPad. The same choice on New Session before Send? It must mean the same on Mac, iPhone and iPad.

## 4. Constraints

- Keep the design language (`Principles`, `Patterns`, `Components`; companion `C-*`). Colour roles, not hex values. The Mac font is the terminal font.
- The sidebar order rules and the hold rule stay.
- For each part of your design, tag it: (a) token or renderer change, (b) new SDUI node or prop, (c) plugin content (words, grouping, order), (d) new plugin logic. Prefer (a) and (c).

## 5. Deliverables

Put this round on page `r1`, at most 6 boards: 1280 Mate dark and 640 Mate light for the Mac, phone dark/light only where they differ. 2–3 distinct directions that answer questions 1–6, your recommendation, and a handoff list with every change tagged (a)–(d).
