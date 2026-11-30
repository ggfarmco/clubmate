# Font fallback — rules

Claude Design, canvas "Clubmate · Font fallback" (https://claude.ai/artifact/8H5DL1uGFsMw9rsscV5DqK), one round, 30 Nov 2026. Brief and facts: `design/font-fallback-brief/`. All pages in one file: `boards.html`. **The user ruled on 30 Nov 2026: the default stays JetBrains Mono only; the fallback is an option in Settings.** The designer's pick (C) is not taken.

## Ruling

**User's ruling (30 Nov 2026):** "JB Mono, фолбэк — опция". The default font does not change (the empty field is the built-in JetBrains Mono). The user also ruled (30 Nov 2026) to bundle Atkinson Hyperlegible Next and Mono (the variable fonts, about 350 KB, OFL), so they are in the font menus without an install. The build adds the Fallback setting below, so a user who picks another interface font (for example Atkinson Hyperlegible, which has no Cyrillic) can choose the font for the letters it does not have. A, B and C stay as drawn examples of such a pair; the role and size rules for an Atkinson default (`font.id`, `textScale`, the 13 pt body) are not built.

The round started from this request: the user wants Atkinson Hyperlegible as the main font and JetBrains Mono as the fallback for the glyphs Atkinson does not have.

| Direction | Fonts | The designer's pitch |
|---|---|---|
| Baseline | JetBrains Mono only | Today. |
| A | Atkinson Hyperlegible Mono, then JetBrains Mono | Keeps the mono look and changes the letter shapes. Russian is 11 % taller and its cells are narrower (600 against 632 units), so mixed lines are not on one grid; a line holds 12 % fewer letters at 13 px. |
| B | Atkinson Hyperlegible Next (proportional), then JetBrains Mono; code stays in the Terminals font | Prose reads best and a line holds about 26 % more English letters. Russian looks 11 % taller and heavier. |
| **C (pick)** | B with the fallback scaled to 0.90 | The x-height of Russian and English is the same (6.4 px) and the cap heights are almost the same (8.7 and 8.5 px). Not advised on A: it fixes the height but Cyrillic cells become 540 against 632 units. |

Boards: `R1-Compare` (baseline, A, B, C side by side), `R1-Agents-C-1280` (Mate dark), `R1-Agents-C-640` (Mate light), `R1-Settings`. A is in `rounds/` (`R1-Agents-A-1280`, `R1-Agents-A-640`). Each Agents `.dc.html` has a `direction` tweak (base, a, b, c) on the canvas.

## Fonts

- Atkinson Hyperlegible Next (proportional): Regular 400 and Bold 700 only. Atkinson Hyperlegible Mono: Regular and Bold. Source: `googlefonts/atkinson-hyperlegible-next` and `googlefonts/atkinson-hyperlegible-next-mono`, `fonts/ttf/` (SIL OFL 1.1).
- JetBrains Mono: already bundled (`client/ClubmateDocument/Sources/ClubmateDocument/Web/JetBrainsMono.ttf`).
- Atkinson (both) has no Cyrillic (0 of 64 letters А–я, no Ё). It also lacks → ↑ № ⌘ ⌥ ⏎ ⎋ ✓ (measured by the designer on the files); JetBrains Mono has them all. Without a fallback macOS draws Cyrillic in Helvetica.
- Atkinson Next has tabular figures: each is 632 units wide, the same as one Atkinson Mono cell.

Metrics per 1000 em:

| | Atkinson | JetBrains Mono |
|---|---|---|
| x-height | 496 | 550 (+11 %) |
| cap height | 668 | 730 |
| advance of "n" | Next 550; Mono 632 | 600 |
| ascender to descender | 1300 | 1188 at the 0.90 scale |

## Rules

- **Pair everywhere.** The sidebar, titles, chrome, settings and the transcript use the same pair. Only the role changes the font: words, IDs and numbers, code.
- **Roles.** Words: `font.ui` (Atkinson Next). IDs: `font.id` (new): paths, hashes, IDs, branch names; Atkinson Mono when `font.ui` is Atkinson Next, else `font.ui`. Code, commands, diffs, line numbers and inline code: `font.code` = the Terminals font, no change. Counts, times, badges and columns: tabular figures (`tnum`).
- **Size.** `textScale` = 550 ÷ x-height(ui), clamp 1.00…1.15, rounded to 0.5 pt (Atkinson: 1.11, body 13 at interface size u = 12). Body, caption, title, heading = t, t−1, t+1, t+4 with t = round(u × textScale). Rows, controls, radii and spacing stay on u. Code stays at u.
- **Fallback scale.** `fallbackScale` = x-height(ui) ÷ x-height(fallback), clamp 0.80…1.00 (496 ÷ 550 = 0.90). On when "Match x-height" is on (default).
- **Line height** does not change: `rowHeight` = 20, a fixed value, never "normal". A fallback glyph must not make a line taller.
- **Weight.** Strong is 600 when `font.ui` has it, else 700 (the Atkinson files have 400 and 700 only). The fallback uses the same weight.
- **Mono feel.** The columns stay (counts, times and badges use tabular figures); the labels are no longer mono.
- **Empty field** (today): the built-in JetBrains Mono, nothing changes.
- **Phone.** No change: the Companion has no font setting; it draws text in the system font (which has Cyrillic) and code in the bundled JetBrains Mono (`BundledFonts.register()` in `CompanionApp`, `MonoFont.swift`). The Mac setting does not reach the phone. Round 1 has no phone board.

## Settings UI (Settings → General)

Option 3 of the designer. One **Fallback** row under **Interface font**, with a **Match x-height** toggle (on by default) at its right and a one-line detail ("For letters that the interface font does not have. Atkinson Hyperlegible Next has no Cyrillic: Russian uses the fallback, scaled to 90 %."). A **Preview** row shows a mixed line. **Font size** detail: "Rows and spacing use this size. Text shows at 13, because Atkinson has a smaller x-height than JetBrains Mono."

- **Plugin fonts** table: columns Page, Font, Size, Fallback. A page with its own font gets its own Fallback menu, which starts as "Same as interface". A page on the interface font shows "uses the interface pair" and no menu.
- **Empty** (default): "JetBrains Mono · built in", greyed; no warning (it is always on the Mac).
- **Another font picked:** the app reads both x-heights from the font files and sets the scale; "Match x-height" off = ×1.00.
- **Fallback missing on this Mac:** the field has a danger outline and one warning line ("‹Font› is not installed on this Mac. Clubmate uses JetBrains Mono (built in) until you install it."), buttons "Choose another…" and "Use built in". The app uses the built-in font; the saved value stays, so the font comes back when the user installs it.
- **Interface font empty:** the Fallback row is greyed and says it is not needed for Russian and English (JetBrains Mono has these letters).
- The Terminals font keeps its own font list; this setting does not change terminals.
- Why not "a Fallback field next to each family field": most users set one pair; five menus for one decision is too much. Why not one global row alone: a plugin font with other metrics needs its own scale.
- Seen on the board: the Preview row draws the code words as blank light chips on the dark pane; fix it in the build (the chips take the code colours).

## Handoff for the builder

The user picked "default unchanged, fallback as an option". Build: the Fallback setting and the cascade; not `textScale`, `font.id` or other role changes for an Atkinson default. Default font does not change.

- `client/ClubmateKit/Sources/ClubmateKit/AppSettings.swift`: `interfaceFontFamily` stays; add `interfaceFallbackFamily` (empty = built in), `matchXHeight` (default true), and per-pane `paneFallbackFamilies` next to `paneFontFamilies` (absent = "Same as interface").
- `client/Clubmate/Theme/Theme.swift`: `font(_:size:)`, `nsFont(_:size:bold:)` and `css(_:)` build a cascade: the chosen family, then the fallback (scaled by `fallbackScale`), then the built-in JetBrains Mono. AppKit: a `NSFontDescriptor` with `.cascadeList`; SwiftUI: the same `NSFont` through `Font(nsFont)`. CSS: `font-family: "Atkinson…", "<fallback>"`; a CSS cascade has `size-adjust` only on an `@font-face` of the fallback, so the document page declares a scaled face of the fallback (for example `"JetBrains Mono Adj"` with `size-adjust: 90%`), as the Fonts board does. Add `textScale` and the role fonts (`font.id`, `font.code`) to the theme; the type steps use `t` (rules above).
- **Open risk (the designer's claim, not checked in the app):** a Core Text cascade list has no `size-adjust`. Test in the app before the build is called done: a fallback descriptor with a 0.90 font matrix, or a text pass that sets the size on Cyrillic runs. If neither works, the fallback is B (no scale) and the settings drop "Match x-height".
- Ghostty (terminals): not changed by this feature. If the user also wants the pair in the terminal, repeat `font-family` in `ghostty.conf` (Atkinson Mono first, JetBrains Mono second); ghostty has no per-glyph scale.
- `client/ClubmateDocument/Sources/ClubmateDocument/BundledFonts.swift` and `Web/`: register the four Atkinson TTFs (the same way as JetBrains Mono) and put the `@font-face` rules for them and for the scaled fallback in the document CSS (`Web/*.css`).
- `client/Clubmate/App/SettingsView.swift` (and `FontFamilyPicker`, `PluginSettingsPage.swift`): the Fallback row, the toggle, the Preview row, the plugin table column, the four states above.
- `THIRD_PARTY_LICENSES.md`: add Atkinson Hyperlegible Next and Mono (SIL OFL 1.1, Braille Institute of America, Inc.; copyright lines are in the font files' name tables).
- Tests: `AppSettingsTests` for the new keys and the defaults (empty = built in; missing = built in, value kept); a `Theme` test for `fallbackScale` and `textScale` from the x-heights; a UI check of the settings row.
- The design language: update `.claude/skills/clubmate-ui/references/design-language.md` (type tokens: `font.fallback`, `fallbackScale`, `font.id`, `textScale`, tabular figures) as a separate named step after the pick.
- Docs: `docs/` section on fonts and Settings.

## Not decided

- Whether C can be built on Core Text (the open risk above).

## Built (feat/font-fallback)

- Default unchanged. Atkinson Hyperlegible Next and Mono are bundled as variable fonts (weights 200–800, so semibold 600 exists) and registered with JetBrains Mono.
- Settings → General: Fallback row under Interface font (greyed while the interface font is the terminal font, System or System monospaced), a Preview row with a mixed line. A plugin page whose pane has its own family gets a "‹Page› fallback" row ("General · …" follows General).
- Differences from the board: no Match x-height toggle and no scale (spike #1493); the missing-font state is the row's caption plus a "Use built in" button, without a danger outline or "Choose another…" (the menu is beside it); the plugin fallback is a row on the plugin's page, not a column in a General table (today the per-pane fonts live on the plugin pages); no `textScale`, `font.id` or tabular-figure changes.
