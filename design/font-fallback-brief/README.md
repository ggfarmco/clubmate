# Font fallback brief

Concept and one Claude Design round for "primary font + fallback font" (30 Nov 2026): Atkinson Hyperlegible as the main font, JetBrains Mono as the fallback for the glyphs Atkinson does not have (Cyrillic). No product code.

**Status: ruled by Claude Design in round 1 (pick: C, Atkinson Next with the fallback scaled to 90 %). The user has not picked yet.** The ruling and the boards: `design/features/font-fallback/` (`rules.md`, `boards.html`, `R1-*` as `.dc.html` and `.png`; A in `rounds/`).

Canvas "Clubmate · Font fallback": https://claude.ai/artifact/8H5DL1uGFsMw9rsscV5DqK. Chat: https://claude.ai/chat/ff2d0e20-4416-45ac-88f9-66fa88f99467. Pages: Today (`Main`: two real shots; `Fonts`: the faces, the `@font-face` block, a sample line each), Language (`Agents-Mate-1280`, `Tokens`, `Components`, `Drawn-Views`, `C-Components`), Round 1 (six boards). Assets: cm.css `/_blob/5b384b9a3fc423c9fa293ced57dba134`, c.css `/_blob/96f1bf978468ce5b8e09f61b7b6333e7`, Atkinson Next Regular `e1307e92…`, Bold `f3695ca3…`, Atkinson Mono Regular `be5a27ed…`, Bold `a05418d6…`, JetBrains Mono `d50cfd3a…`, shots `c9dc1128…` (Mac 1280 Mate dark) and `003e6485…` (Mac 800 Mate light).

- `concept.md`: the facts (checked with CoreText), the directions, the questions.
- `prompt.md`: the brief as sent.
- `round-1.html`: the six boards of round 1 as one self-contained page (1.5 MB, the fonts as `data:` URIs; built with `scripts/design/boards-page/build.mjs` from `round-1.json`; the boards were built without their `@font-face` lines and with one font stylesheet, so each font is inlined once; that stylesheet is `design/features/font-fallback/r1-fonts.css`, and the build note in `design/features/font-fallback/boards.json` says how to build again).
- `canvas.json`: the canvas layout after round 1.

The shots on page Today are real ones from the Mac test app (scripts/test-app.sh, a fake agent with Russian and English in the transcript and the session titles; 30 Nov 2026). No phone shot: the Companion has no bundled font.

Round 1 took about 12 minutes of designer time; one exchange; the tab was closed after it.
