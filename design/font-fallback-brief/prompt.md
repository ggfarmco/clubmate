# Brief for Claude Design · font fallback

Sent on 30 Nov 2026 as one paragraph in the chat of the canvas https://claude.ai/artifact/8H5DL1uGFsMw9rsscV5DqK (chat https://claude.ai/chat/ff2d0e20-4416-45ac-88f9-66fa88f99467). The facts behind it: `concept.md`.

## Round 1

New canvas "Clubmate · Font fallback". Page Today: `Main` has 2 real shots of today's Agents screen from the Mac app (1280 Mate dark, 800 Mate light; a test instance with a fake agent, Russian and English mixed in the transcript and the session titles); `Fonts` has the uploaded fonts (Atkinson Hyperlegible Next Regular and Bold, Atkinson Hyperlegible Mono Regular and Bold, JetBrains Mono), one `@font-face` block to copy, and one sample line for today and for each direction. Page Language: `Agents-Mate-1280`, `Tokens`, `Components`, `Drawn-Views`, `C-Components`; cm.css and c.css are assets of the canvas.

The question: the user wants Atkinson Hyperlegible as the main font and JetBrains Mono as the fallback for the glyphs that Atkinson does not have. The brief gives the facts of `concept.md` (no Cyrillic in Atkinson, the metrics per 1000 em, Helvetica today when Atkinson is picked, the cascade list) and asks for round 1 on page `r1`, at most 6 boards, 1280 Mate dark and 640 Mate light, a phone board only where it differs. The full boards are the Agents screen with Russian and English mixed in one line and one paragraph.

Directions: A Atkinson Hyperlegible Mono + JetBrains Mono fallback; B Atkinson Hyperlegible Next for prose + JetBrains Mono fallback, code stays JetBrains Mono; C as A or B with the fallback scaled to the Atkinson x-height (`size-adjust` about 90 %); baseline today's JetBrains Mono (one column in a compare board). Suggested set: a compare board (the same transcript excerpt in baseline, A, B, C), full Agents screens at 1280 dark, 640 light for the best two, one settings board.

Settings question: one "Fallback" field next to each font family field (the interface font and each plugin font), or one global fallback; the default; the empty field; a missing fallback font. Also: line height and size with another x-height; the same pair in the sidebar, titles and chrome; the mono feel of the design language with B.

Asked for: a ruling with the designer's one-line pitch for each direction, the pick, and what changes in the design language. The default font does not change; the user picks.

## Round 2 (follow-up)

None yet.
