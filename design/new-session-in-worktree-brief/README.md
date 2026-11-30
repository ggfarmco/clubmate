# New session in another worktree brief

Design pass on starting an agent session in another worktree of the workspace without switching the workspace to it, 30 Nov 2026. The user's words are in `prompt.md` § 1.

Canvas "Clubmate · session in worktree": https://claude.ai/artifact/Xm4UDYDKE5YdDg5UymT6P3 (pages Today: real shots; Seed: the agreed codex-agent boards Final-Agents-1280-Mate, Final-C-Phone, Final-Rules as `Seed-*`; Language: Principles, Patterns, Components). Chat https://claude.ai/chat/191ba8f2-2ff7-4a12-9176-8f4f74de691a. Assets: cm.css `/_blob/88690048d0f78e02518f698ed9232db9`, c.css `/_blob/43b7183275d644eb86039690fd5818b5`, Principles logo `/_blob/7086f43ab764f2db2ac34db59bbecd9b`, shots `today/mac-1280-agents-worktrees.jpg` `/_blob/87b47225bf3d21be48f6734531dc5b7a`, `today/mac-1280-new-in-worktree.jpg` `/_blob/6c78a17ca71e5a602a4e024d93b5fb75`, `today/mac-1280-title-switcher.jpg` `/_blob/59900a5e761658dfe824d83490720d9a`.

- `prompt.md`: the brief. It was sent as one paragraph (newlines folded to spaces).
- `round-1.json`, `round-1.html`, `boards/r1/`: round 1 (A: + on each worktree group header; B: New session in… ⌥⌘N picker; C: "in main ⌄" before Send, phone only; designer's pick A + B). The user did not pick: "мне кажется B может быть очень кстатти учитывая какие изменения мы готом в сессии "Codex и под-плагины, может согласуй с ним и вернись к дизайнеру"". The orchestrator agreed B with the session "Codex и под-плагины" (agt_91c8af4d50bf10df).
- `prompt-r2.md`: the round 2 brief (B only: one picker on ⌃⌘N that replaces the + ⌄ popover, Agent field list with state words, gated repo, phone With/In sheet).
- `round-2.json`, `round-2.html`, `boards/r2/`: round 2, B as one picker "New session in…" on ⌃⌘N. The user took it as the final set (30 Nov).
- `final.json`: the page config for `design/features/new-session-in-worktree/boards.html`.
- The ruling and the final boards are in `design/features/new-session-in-worktree/` (`rules.md`, `boards.html`, `Final-*.dc.html` + PNG; rounds 1 and 2 in `rounds/`).
- `today/`: real test-app shots, 1280 Mate dark, 30 Nov. A scratch repo "shop" with worktrees `main`, `feat/review-panel` (current) and `fix/invoice-rounding`, two fake-agent sessions in each; dark by day through a local `-ShotDark` check in `GhosttyApp.systemIsDark` (built, then reverted). No phone shot (the Seed board `Final-C-Phone` stands for the phone New Session); no shot of the `feat/agent-modules-ui` build (the Seed boards stand for the + ⌄ menu).
