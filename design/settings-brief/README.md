# Settings brief

Design pass on the Mac Settings window: the whole look, where the Mac's name and colour live, and a shortcut editor, 28 Nov 2026.

The user's words are in `prompt.md` (Russian as written, and the translation sent to the designer).

Canvas "Clubmate · settings": https://claude.ai/artifact/FBiD9yJ28Niuax9Huf6epb (pages Today: `Main` with the real shots; Seed: Tokens, Components, Patterns, Principles, Agents-Mate-1280, Mac-Settings-Remote from `design/language/source/`; r1: the round; final: the picked set). Chat https://claude.ai/chat/0b97ff48-f612-4c6d-8c2a-bbc3ccb4032d. Assets: cm.css `/_blob/915f8ed6a0da115efa4706badd71198d`, app icon `/_blob/f25ddcdc2ef0f1e94414f53b266f13e1`, shots: `today/mac-general-dark.png` `/_blob/5d7ad20f93f645268863a002d500b84f`, `today/mac-general-light.png` `/_blob/6102b2d2e90869aa01fb3e6a06701907`, `today/mac-shortcuts-dark.png` `/_blob/aa54fe373457c0fcea346d632c99d66e`, `today/mac-remote-dark.png` `/_blob/10e34fc140046e2122bbf3eda88bca9a`, `today/mac-agents-dark.png` `/_blob/e9f5764c873427fb5bc56ef7e41351dd`.

- `prompt.md`: the brief as sent.
- `today/`: test-app shots of the Settings window (720×560 pt at 2×), `make app` of 037ede886: General dark and light, Shortcuts, Remote (with `--remote-fixture`), Agents.
- `round-1.json`: the round page config. Build: `mkdir -p "$TMPDIR/boards-page/rounds"; node scripts/design/boards-page/build.mjs design/features/settings/rounds design/language/html/assets design/settings-brief/round-1.json design/settings-brief/round-1.html`.
- `round-1.html`: the round as one self-contained page (what the user picked from).
- `final.json`: the final page config. Build: `mkdir -p "$TMPDIR/boards-page/rounds"; node scripts/design/boards-page/build.mjs design/features/settings design/language/html/assets design/settings-brief/final.json design/features/settings/boards.html`.
- The ruling and the boards are in `design/features/settings/` (`rounds/` holds round 1 as drawn).
