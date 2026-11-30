# Round 2: direction B only, refined

Thank you for round 1. The user did not pick a final set. Their words: "мне кажется B может быть очень кстатти учитывая какие изменения мы готом в сессии "Codex и под-плагины, может согласуй с ним и вернись к дизайнеру"" (in English: B can fit very well with the changes made in the session "Codex and sub-plugins"; agree it with that session and come back to the designer).

That session's agent-modules UI is now in main: the + ⌄ popover (New session ⌘N · New in worktree… · New session with [agent rows], ⌃⌘N), the worktree form with an Agent field, and the phone New Session title that picks the agent (page Seed). Its rules for round 2:

1. One picker. B replaces the + ⌄ popover: "New in worktree…" and the "New session with" agent rows go; the agents move into B's Agent field. One key: ⌃⌘N opens B. No ⌥⌘N (two keys for one picker). ⌘N stays: default agent, current worktree. ⌥-click on + (or on a group header +, if you keep A as a mouse shortcut) opens B set to that worktree.
2. Agent field: it keeps the per-agent state words: "install · about 400 MB", "sign in", "sign-in failed", "default", "can't run here" with the reason in a repo with Tool call gates. That refusal depends on the picked worktree's repo, so the words change when the worktree changes: draw that state. "⇥" cycling does not scale, because N agents are coming: the field opens a list (filter past 8) with "Manage agents…" as the last row (it opens Settings › Agents). The default-agent setting decides "default" and what ⌘N starts.
3. Limits: SDUI popovers have no submenus; today's popover is a fixed 408 pt wide. B must fit as a list with a footer field.
4. Phone and iPad: B's With/In sheet replaces today's title agent picker and uses the same plugin data (the agent list with state words + the worktree list).
5. The agent is fixed at birth (Seed-Rules Q1 C): the "⑂ main" badge must not offer an agent change.
6. Handoff: docs/shortcuts.md changes for ⌃⌘N and the ⌥-click in the same commit.

One fix from round 1: in r1-After the tooltip reads "Runs in .worktrees/main". `main` is the repo's home folder (the checkout root), not `.worktrees/main`; only other branches live in `.worktrees/<branch>`.

Put round 2 on page `r2`, at most 6 boards (1280 Mate dark, 640 Mate light, phone dark/light only where they differ): B refined with these rules; the Agent field's list open; the gated-repo state after a worktree change; the phone/iPad With/In sheet; the after-start state; a handoff board with every change tagged (a)–(d). Leave page r1 as it is.
