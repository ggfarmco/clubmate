# Sessions declutter brief

Design pass on the Mac Agents view: the sessions sidebar, the session header popover, the composer footer and the status bar hints, 28 Nov 2026.

The user's words are in `prompt.md` (Russian as written, and the translation sent to the designer).

Canvas "Clubmate · sessions declutter": https://claude.ai/artifact/5Zbhg7wbX5z5Fs12TkeVm9 (pages Today: the user's real shots; Seed: AG-A-Run-1280-Mate, AG-A-Tree-640-MateLight, C-AG-A-Agents, AG-Rules from `design/archive/canvas-2026-11-16/`, and CH-A-1280 from `design/features/compact-session-header/r1-A-1280`; r1: the round; final: the picked set). Chat https://claude.ai/chat/22dec5e1-2480-4ec2-869e-9b1f85ceef2f. Assets: cm.css `/_blob/85541143d0d192421d07a2ad7645a38c`, c.css `/_blob/f093aa875b0e6d00b340f39e2feae1ca`, shots: `today/mac-1280-agents.png` `/_blob/9cb1d886e494a7359d7e6ac101a00d58`, `today/mac-context-popover.png` `/_blob/16a59d5a9184c30ae35d85ba1acbfc1a`, `today/mac-composer-footer.png` `/_blob/0ee96c45ced152eb873b61a7836d8605`, `today/mac-status-bar.png` `/_blob/9f221a4cf73483f4a8d995c5c0d0140c`, `today/user-needs-you-group.png` `/_blob/9c543824d20adcdc01399a9a497c0feb` (sent by the user after the pick, with the word "вот": the tree's Needs you group repeats the chip).

- `prompt.md`: the brief as sent.
- `today/`: the user's own screenshots (Mac 1280, Mate dark).
- `round-1.json`: the round page config. Build: `node scripts/design/boards-page/build.mjs design/features/sessions-declutter/rounds design/language/html/assets design/sessions-declutter-brief/round-1.json design/sessions-declutter-brief/round-1.html`.
- `round-1.html`: the round as one self-contained page (what the user picked from).
- `final.json`: the final page config. Build: `mkdir -p "$TMPDIR/boards-page/rounds"; node scripts/design/boards-page/build.mjs design/features/sessions-declutter design/language/html/assets design/sessions-declutter-brief/final.json design/features/sessions-declutter/boards.html`.
- The ruling and the boards are in `design/features/sessions-declutter/`.
