# Font fallback — concept

30 Nov 2026. The user wants Atkinson Hyperlegible as the main font of Clubmate, and JetBrains Mono as the fallback for the glyphs that Atkinson does not have (Cyrillic). No product code yet.

## Facts (checked with CoreText, 30 Nov 2026)

- Atkinson Hyperlegible Next (proportional) and Atkinson Hyperlegible Mono have no Cyrillic: 0 of 64 letters А–я, no Ё. JetBrains Mono has all of them.
- If the user picks Atkinson today, macOS draws Cyrillic in Helvetica. A CoreText cascade list (`kCTFontCascadeListAttribute`) makes it JetBrains Mono. In CSS it is `font-family: "Atkinson…", "JetBrains Mono"`.
- Metrics per 1000 em:

  | | Atkinson | JetBrains Mono |
  |---|---|---|
  | x-height | 496 | 550 (+11 %) |
  | cap height | 668 | 730 |
  | advance of "n" | Next 550 (proportional); Mono 632 | 600 |

  A Russian word beside an English word in one line looks bigger. In a monospace pair the advances differ too (632 and 600).
- Today all UI text is JetBrains Mono (built in, commit 5c15abedb). The design language is mono-based.
- The user can already pick the interface family and per-pane families. Settings → General: row "Interface font" (a family picker; empty means the built-in JetBrains Mono), row "Font size", row "Plugin fonts" (a plugin page can set its own font and size). Code, commands and diffs use the separate Terminals font. Sources: `client/ClubmateKit/Sources/ClubmateKit/AppSettings.swift` (`interfaceFontFamily`, `paneFontFamilies`), `client/Clubmate/Theme/Theme.swift` (`font`, `nsFont`, `css`), `client/Clubmate/App/SettingsView.swift`.

## Directions

- **A** — Atkinson Hyperlegible Mono, JetBrains Mono as the fallback.
- **B** — Atkinson Hyperlegible Next (proportional) for prose, JetBrains Mono as the fallback; code stays JetBrains Mono.
- **C** — as A or B, but the fallback is scaled to the Atkinson x-height (CSS `size-adjust` about 90 %).
- **Baseline** — today's JetBrains Mono only.

## Questions for the designer

- How should the settings look: one "Fallback" field next to each font family field (the interface font and each plugin font), or one global fallback?
- What is the default, what happens when the field is empty, and what does the user see if the fallback is missing on the Mac?
- Line height and size when the fallback has another x-height. Do the sidebar, titles and chrome use the same pair as the transcript? Does the mono feel of the design language survive with B?
- A ruling with one line of pitch for each direction.

## Where the build touches

Theme `font` / `nsFont` / `css` cascade list; Companion `UIFontDescriptor` cascade list; ghostty repeated `font-family`; `BundledFonts` registration; `THIRD_PARTY_LICENSES.md` (Atkinson is OFL). The default font does not change until the user picks.
