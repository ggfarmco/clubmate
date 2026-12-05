# Rex design language: notes for the session windows design

Source: Rex 1.0.0 (build 2275, `com.superlogical.rex`, macOS 15+), installed at `/Applications/Rex.app`, read on 5 Dec 2026. This is inspiration only. Do not copy Rex assets, icons or token files into Clubmate.

File short names used below (all under `/Applications/Rex.app/Contents/Resources/`):

| Short name | File |
|---|---|
| `MS-Modern` | `RexApp_RexMacOS.bundle/Contents/Resources/MaterialStyles-Modern.json` (and `-System`, `-UseTheme`, `-BlendTheme`, `-Sequoia`) |
| `themes` | `SuperUI_SuperDesignTokens.bundle/Contents/Resources/themes.json` |
| `tokens.car` | `SuperUI_SuperDesignTokens.bundle/Contents/Resources/Assets.car` (2,993 colours = 41 themes × 73 roles) |
| `app.car` | `Assets.car` |
| `icons.car` | `SuperBlockIcons_SuperBlockIcons.bundle/Contents/Resources/Assets.car` |
| `bin` | `Contents/MacOS/Rex` (strings only) |
| `docs` | https://www.superlogical.com/rex/docs/reference/mac-settings.md |
| `shot` | `rex/user-glass-panes.png`, `rex/user-splits.png` (the user's screenshots, Mate-free Rex light look; 1 px ≈ 1 pt) |

Colour values in the JSON are "fixed" sRGB colours. The JSON stores them under a key named `light` also in the dark style; that key is not the appearance. Values below are `#rrggbb/alpha`.

## 1. The model: three layers

```
window glass  (NSVisualEffect material + tint, rim)
 └─ sidebar   (on the window glass, no card of its own; rows are glass capsules)
 └─ pane card (backdrop of theme surface at 60–80 %, glass tint, rim light, 1 px stroke, soft shadow)
     └─ pane header (icon, title, controls) + content (terminal, page)
 └─ floating pane (a pane card lifted above the others, stronger edge)
 └─ sheet     (compact density: panes share one surface, split by hairlines)
```

Every material style holds `dark`/`light` × `active`/`inactive` window × `comfortable`/`compact` density. The `inactive` and `compact` blocks are deltas on top of `active comfortable`. Each style has a `panesWithoutGlass` twin (the "Classic" look in `docs`: opaque panes, no glass).

Styles (`MS-*`):
- **Modern**: glass window, glass pane cards. The look in the user's screenshots.
- **System**: pane backdrop `theme:surface` at 50 % opacity, white stroke 0.7 px, active pane fill black 10 %, active stroke 0.8 px.
- **UseTheme**: pane backdrop opacity 0, the active pane gets the theme surface at 100 % and a white 10 % stroke. Inactive panes look like the window.
- **BlendTheme**: as Modern, with the theme colour blended in (`activePane.fill` black, overlay, opacity 0).
- **Sequoia**: the same for macOS 15 (`styles.system`, `styles.useTheme`), without the macOS 26 glass.
- `docs`: Settings > Interface > Appearance: "Interface style: Glass or Classic", "Tint with theme" (on/off), "Specular highlights" (edge highlights on tabs, panes, windows).

### Window (`MS-Modern`, `active.comfortable.window`)

| | Dark | Light |
|---|---|---|
| material | system default | `headerView`, brightness 0.15, saturation 1.2 |
| glass tint | `#000000/0.4` | none |
| rim (specular edge) | off | `white`, strength 1, sampleRadius 12 |
| compact | same | glass insets −20 on all sides (glass bleeds under the edge) |

`windowInnerShadow` (all styles): overlay blend, blur 2.5, offsetY 1.5, colour role `macOS:content`, radius mode `concentric`, `isEnabled: false`.

`docs` lets the user override: window transparency, background blur (sharp … 2× system), saturation (grey … 2× system), brightness, "Use system appearance when inactive".

### Pane card (`MS-Modern`, `active.comfortable.pane`)

| | Dark | Light |
|---|---|---|
| backdrop | role `theme:surface`, fallback `#0d1117/0.8` | `#fafafa/0.6` |
| glass tint (role `canvas`) | `#100c1a/0.35` | `#f4edda/0.1` |
| rim | sampled light, sampleRadius 12, sampleSaturation 2, sideLighting 0.6, strength 0.7, replaces glass edge | same |
| stroke | 1 px, outside, below content, `plusDarker`, `#000000/0.05` | same |
| shadow | offsetY 4, blur 4, opacity 0.3 | offsetY 4, blur 12, opacity 0.1 |
| glass radius | `matchSurface` | `matchSurface` |

Without glass (Classic, `panesWithoutGlass.pane`, dark): backdrop surface 80 %, two strokes: outside 0.6 px black, inside 1 px white 7 %; shadow as above. Light Classic: strokes 0.7 px black 10 % `plusDarker` + white 10 % `plusLighter`, shadow offsetY 2, blur 5, `#000/0.7` at 0.15.

### Active pane vs other panes (same window)

| Style / appearance | Active pane gets |
|---|---|
| Modern dark | the same backdrop (`#0d1117/0.8`); Classic: white fill at 5 % |
| Modern light | white fill 30 %, `overlay` blend; Classic: `#fbf3dd/0.7` overlay, strokes black 7 % + white 10 %, shadow `#000/0.65` |
| Modern compact dark | white fill 74 % (role content) on the sheet |
| Modern compact light | `#282828/0.3` fill |

So in the comfortable glass look the active pane is almost the same as the others. The difference comes from the user setting (`docs`, Interface > Active Pane): "Highlight active pane edges", colour (accent, a palette colour or text colour), opacity, animation (fade, move, off). And from Inactive Panes: "Content opacity" and "Surface opacity" for unfocused panes. `bin` has `interface.active-panes.active-border*` and `interface.inactive-panes.{content,surface}-opacity`; no defaults are stated.

### Floating pane (`MS-Modern`, `active.compact.floatingPane`)

Glass with tint `#100c1a/0.35`, rim strength 0.7, sideLighting 0; stroke 1 px `plusDarker` black 5 %; shadow offsetY 4, blur 4, opacity 0.1 (dark) / blur 12, 0.1 (light). Classic: opaque surface, outside stroke 0.7 px black 40 % + inside 0.7 px white 15 %. `bin`: `FloatingPaneElevation`, `FloatingPaneResizeHandle`, `FloatingPaneTabMorph` (a floating pane morphs into a tab), minimised floating panes line up in a tab corner (`docs`).

### Dividers and sheets (compact density)

| | Dark | Light |
|---|---|---|
| `paneDividers` | 1 px, opacity 0.7, `plusLighter`, between panes only | 1 px, 0.7, `plusDarker`, including top and bottom |
| `horizontalSheet.dividers` / `verticalSheet.dividers` | 1 px, 0.5, `plusLighter` / `overlay` 0.4 | 1 px, 0.7, `plusDarker` |
| `drawsCompactBoundaryLines` | `vertical` | `horizontal` |
| `paneSheet.glass` | tint `#1e1e1e/0.1`, bottom inset −1 | style `clear`, tint `#ffffff/0.5` |

Each divider also has a rim (sampled, strength 0.5–1.5, offset −0.5 … −1.5) so the hairline reads as a lit edge. Primary/secondary divider lines are present but `isEnabled: false`.

## 2. Geometry

The radii are not in the JSON. Every radius is `matchSurface` or `concentric`: `bin` has `windowConcentricRadii`, `containerConcentricRadius`, `containerConcentricRadiusWithMinimum:`, `__glassCornerRadius`, `cornerRadiusScale`. A pane radius = the window corner radius minus the inset, with a minimum. Measured on `shot` (1 px ≈ 1 pt):

| Item | Value |
|---|---|
| window edge → pane card (top, right, bottom) | 8–9 pt |
| gap between two pane cards (side by side and stacked) | 8 pt, plus the 1 px stroke |
| pane card corner radius | ≈ 10 pt |
| window corner radius | ≈ 18 pt (system, macOS 26) |
| pane header row | 32–36 pt; title baseline at ≈ 20 pt from the card top |
| sidebar width | ≈ 245–270 pt (user resizable, `sidebarWidth`) |
| sidebar row | 32 pt high, inset ≈ 11 pt from the window edge, capsule radius ≈ 12 pt |
| section label to first row | ≈ 18 pt |
| terminal text inset in pane | ≈ 12 pt (setting Padding X / Y) |

The gap shows the window glass between cards. Each card edge is drawn as: 1 px dark stroke (`#BEC0BC` in the light shot), then 1 px white rim (`#F1F5ED`), then the card fill. This is the "specular" edge.

## 3. Density: comfortable vs compact

`docs`: "Pane style: Comfortable or Compact (surfaces and spacing)", also for the quick terminal; `bin` search keywords: "compact comfortable pane density padding gaps spacing".

- **Comfortable**: each pane is a separate glass card with gap, shadow and rim. No boundary lines (`drawsCompactBoundaryLines: false`).
- **Compact**: panes sit on one sheet (`paneSheet`, `horizontalSheet`, `verticalSheet`) with no gaps; 1 px hairline dividers between them; the active pane is marked by a fill; tab container insets 1 pt.

## 4. Active vs inactive window (`MS-Modern`, `inactive` deltas)

| | Dark | Light |
|---|---|---|
| window material | `hudWindow`, tint `#1e1e1e/0.5` (role canvas) | `underPageBackground`, rim strength 0 |
| pane backdrop | `#000000/0.5` | unchanged |
| pane glass tint | `#1e1e1e/0.3` | unchanged |
| pane rim | — | sideLighting 0.2, strength 0.2 (was 0.6 / 0.7) |
| pane strokes | off (Classic) | — |
| active pane fill | white 5 % → 2 % | Classic: `surfaceRaised #f6f6f6/0.5` |
| tab container | white 5 % → 3 % (compact 2 %) | unchanged |
| tab selection | + 1 px stroke white 5 % | tint stays 25 % |
| compact dividers | 0.5 px, opacity 0.55, blend automatic, including top and bottom | 1 px, opacity 0.4 |

So an inactive window loses the lit edges and the saturated glass. It turns into a flat grey (dark) or the page background (light). The layout does not change.

## 5. Tabs and sidebar rows

`MS-Modern`, `active.comfortable`:

| State | Dark | Light |
|---|---|---|
| tab container | fill white 5 % | fill black 5 %, `plusDarker`, role content |
| hover | backdrop white 13 % + fill white 5 % `overlay`, no glass | fill black 5 % `plusDarker`, role contentSecondary, no shadow |
| selected | glass capsule, radius `matchSurface` | glass, tint `#1e1e1e/0.25`; shadow offsetY 1.5, blur 3.5, opacity 0.15 (compact: tint white 25 %, shadow black) |

In `shot` the selected sidebar row is a raised glass capsule: lighter fill, a white 1 px highlight on top and bottom, a thin dark edge. Other rows have no fill. Section labels ("Onboarding", "sunlit-summit") are small grey text with no fill.

Tab layout (`docs`, Interface > Toolbar): above, below, left or right of the panes; left/right is the sidebar. Toolbar: always, on hover, hidden. Tab icons: 0–3 per vertical tab, up to 5 per horizontal tab; colour always / for active panes / for active tabs / never.

Tab states (`docs`, Notifications > Program Activity): "working dots, progress pies, and needs-attention dots and messages"; states Working, Blocked, Error, Done; "Animate blocked tabs" (bounce the icon, scroll the message). The brief's spinner / symbol / blue dot come from reviews.

Pane header (`shot`, `bin` `PaneHeaderActions`): program icon + title at the left; split right, split down, float, zoom, close at the right, in tertiary grey. `docs`: header always / on hover / hidden; `bin`: `PaneHeaderShortcutReveal` (keys show on hover), `PaneHeaderWindowDragView` (drag the header to move the pane or tear it off).

## 6. Colour roles and themes

`themes`: 41 themes (27 dark, 14 light). A theme holds 6 source colours (background, foreground, cursor, cursorText, selectionBackground, selectionForeground) + 16 ANSI, and Rex generates 256 palette colours and **73 semantic roles** from them (`paletteGenerate: true`, `paletteHarmonious: true`). The same roles are in `tokens.car` as named colours (`<theme>/<role>`, Display P3) and in `cssVariables` (`--super-bg`, `--super-sidebar`, `--super-raised`, `--super-pane`, `--super-border`, `--super-border-strong`, `--super-hover` …).

Role groups:
- surfaces: `canvas` (= background), `surface`, `surfaceSubtle`, `surfaceRaised`, `terminalBackground`, `controlOnOverlay`
- edges: `strokeSubtle`, `stroke`, `scrollbarHover`
- controls: `control`, `controlHover`, `controlPressed` (foreground at a small alpha)
- text: `content`, `contentSecondary`, `contentTertiary`
- accent ×10: `accent`, `accentSolid`, `accentOnSolid`, `accentContainer`, `accentOnContainer`, `accentBorder`, `accentDim`, `accentDimSubtle`, `accentLine`, `accentRingOuter`
- status ×6 each: `danger`, `success`, `warning`, `info` (+ `Solid`, `OnSolid`, `Container`, `OnContainer`, `Border`)
- terminal: `terminalForeground`, `terminalCursor`, `terminalSelection*`, `terminalAnsi0–15`

How the roles derive from background → foreground (median of all themes, my computation from `themes`):

| Role | Dark (27) | Light (14) | Mate role nearest (`cm.css`) |
|---|---|---|---|
| surface | 2 % | ≈ 0 % | `--bg` |
| surfaceSubtle (sidebar) | 4 % | 5 % | `--s1` 4 % |
| surfaceRaised | 9 % | ≈ 0 % (lighter than bg) | `--s2` 7 % / `--s3` 11 % |
| strokeSubtle | 17 % | 8 % | `--bd` 12 % |
| stroke | 28 % | 20 % | `--bd2` 22 % |
| contentSecondary | 62 % | 75 % | `--t3r` 62 % / 72 % |
| contentTertiary | 47 % | 59 % | `--t4r` 42 % / 50 % |
| control / hover / pressed (alpha of fg) | 2.0 / 4.2 / 7.5 % | 2.1 / 4.8 / 9.0 % | `--hov` 6 % / `--prs` 11 % |
| accentDim / Subtle / RingOuter (alpha) | 10 / 5 / 14.5 % | 12 / 6 / 18 % | `--ac-bg` 15 % |
| accentContainer | 14 % of the way to accent | 8 % | `--ac-bg` |

Example, Merino Dark: canvas `#0c0e11`, surfaceSubtle `#131519`, surface `#101319`, surfaceRaised `#1e2023`, strokeSubtle `#2f3135`, stroke `#424549`, content `#e7edf3`, contentSecondary `#83878b`, accent `#4582f9`. Silver Point Light: canvas `#f4f4f4`, surfaceSubtle `#eaeaea`, surfaceRaised `#f7f9fa`, stroke `#cfcfcf`, content `#1a1a1a`.

The material styles use the roles by name: pane backdrop `theme:surface`, glass tint `canvas`, Classic light pane `surfaceRaised`, tab fill `content` / `contentSecondary`, inner shadow `macOS:content`. A theme changes the pane colour; the alphas, blends and geometry stay.

## 7. Typography

No type tokens in the bundle. From `shot`: UI text is the system font (SF Pro). Pane titles ≈ 13 pt regular, primary text colour. Sidebar rows ≈ 13 pt; section labels ≈ 11 pt, secondary grey. `docs`: sidebar text size can follow System Settings' sidebar icon size. Terminal text: the user's monospace font (`terminal.typography.*`).

## 8. Icons

- Pane and toolbar controls are SF Symbols plus custom symbols in `app.car`: `custom.rectangle.split.2x1.righthalf.filled` (split right), `custom.rectangle.split.1x2.bottomhalf.filled` (split down), `custom.rectangle.on.rectangle.front.filled` / `.back.filled` (float), `custom.xmark.capsule`, `custom.back.forwards.capsule`, `custom.shell`.
- Program glyphs in `icons.car`: 177 vector `block-glyph-*` (claude, codex, gemini, git, docker, bash, fish, emacs …). The tab and the pane header show the glyph of the program that runs in the pane, on a small dark rounded tile (`shot`: the `>_` tile).
- Menu bar icon has states: on, off, attention, error, and four working frames (`MenubarIcon1–4`).

## What fits Clubmate

1. **Three layers in a session window: window glass → pane cards → opaque content.** The chat and the nvim are two cards on the window glass. The glass is the window background only; the transcript, the nvim and the terminals keep the opaque Mate `--bg`, so text contrast does not change. SwiftUI/AppKit: `NSVisualEffectView` (or `.glassEffect` on macOS 26) behind, a clipped card view per pane.
2. **Concentric geometry with one gap.** Window inset = gap between cards = 8 pt; card radius ≈ 10 pt, computed as window radius minus inset (SwiftUI `ConcentricRectangle` / container shape on macOS 26, a fixed 10 pt before). The gap shows the glass, so a split needs no divider line.
3. **The card edge is light and thin, not a border.** 1 px outside stroke at about `--bd` strength plus a 1 px light rim inside on top; shadow offsetY 4, blur 4, 30 % in dark and blur 12, 10 % in light. In Mate this is `--bd` + `--sh`-like values, no new colour.
4. **Active pane: almost the same as the others, plus one optional cue.** Rex changes the active pane by ≤ 5 % fill, and lets the user add an edge highlight in the accent and dim unfocused panes. For Clubmate: the focused card gets `--hov`-level fill or an `--ac-bd` edge; unfocused cards keep their content at full opacity (code must stay readable) and only the header text goes to `--t3`.
5. **Inactive window goes flat.** When the window is not key: the glass becomes a flat Mate surface, rims and shadows drop, dividers get thinner. One rule, done through `controlActiveState` / `NSWindow.isKeyWindow`; the layout does not move.
6. **A 32 pt pane header with the same grammar for every movable view.** Icon + title at the left; split right, split down, move to window (Rex: float), zoom, close at the right, in `--t3`, shown always or on hover. This answers brief question 6: a plugin's movable view gets the same header, so a later plugin needs no new design.
7. **Two densities.** Comfortable (cards, 8 pt gaps) for 1280; Compact (one sheet, 1 px hairline dividers, no gaps, active pane by fill) for 800 wide windows and for users who want more code on screen.
8. **Colour roles by fixed ratios from bg/fg.** Rex's medians (surfaceSubtle 4 %, raised 9 %, strokes 17/28 %, hover 4 %) are close to Mate's `--s1`–`--s3`, `--bd`, `--bd2`, `--hov`. The glass tint can be Mate `--bg` at 35–40 % alpha (Rex: canvas at 35 %, window black 40 %). No new colours are necessary.

## What does not fit

- 41 themes, "tint with theme", user overrides of blur, saturation and brightness: Clubmate is Mate dark/light only.
- Sampled rim light (a Metal shader that samples the colours behind, saturation ×2): costly, and it pulls the lime accent and the wallpaper colours into the card edge. Use a fixed 1 px light rim.
- Translucent content (pane backdrop at 60–80 %): the wallpaper shows through behind nvim and terminal text, against Clubmate's contrast rules. Only the gaps and the sidebar show glass.
- Floating panes and pane-to-tab morphs: no Clubmate use case; "move to window" covers it.
- 177 program glyph tiles: Clubmate has its own icon set; a session row shows the agent state, not the program.
- `plusLighter` / `plusDarker` blends everywhere: they make the result depend on the wallpaper; keep them, if at all, for the 1 px rim.
