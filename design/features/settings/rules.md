# Settings window — rules

Two rulings: the window (22 Dec 2026, below) and the shortcut editor (28 Nov 2026, § Shortcut editor). Where they differ the later one wins.

## Ruling of 22 Dec 2026: the window speaks of what you change

Card #9 of the Factory board, the user's words: "Экран настроек хочу сделать его более человечным". The user approved the boards of round 2; they are in `final.html` beside this file (open it in a browser). It replaces the sidebar, the page header, the page body and the pages General, Remote, This Mac and every plugin page of the ruling below (`final-General`, `final-Agents`, `final-ThisMac`). The shortcut editor stays; only its page header changed.

1. **Topics, not plugins.** The sidebar holds search, This Mac, Agents, Voice, Code and terminal, Text and layout, Keep Awake, iPhone and iPad, Shortcuts, and Plugins at the bottom. No row leads to an empty page or to a page with one font on it.
2. **Main settings first.** A page shows its two to five main settings without a scroll; the rest is one fold away. A folded group says beside its title what is on inside.
3. **A row is a sentence.** Title, one caption under it that says what happens, the control flush right. No version, id or path in a caption unless the user needs it to act.
4. **Search is the way in.** ⌘F finds a setting by title, caption, value, choice and old name ("remote", "general"). ↩ lands on the row and changes nothing; a second ↩ uses the control. A control that cuts something off, asks to confirm or starts work at once (Allow companion devices, relay, Neovim, a plugin's switch, Reset, an agent's Install or Sign in…, an import) needs ⇥ first.
5. **All plugins on one page.** Plugins is a grid of cards with a switch, search and Restart under the pointer. The settings of a plugin without a topic are a fold under the grid.
6. **A failure is seen from anywhere.** A stopped, off or starting plugin marks its topic in the sidebar; its page says what does not work and has Restart or the switch.
7. **Fonts are in one place.** Text and layout has the interface font, the terminals font and Plugin fonts: only the plugins that have a font of their own, and Another plugin.
8. **Keyboard.** ↑ ↓ walk the page list, ⇥ or → goes into the page, ⎋ goes back (`docs/shortcuts.md` § Settings window). The window reads the keys itself, not through SwiftUI focus, so it works with Keyboard navigation off in System Settings.

What the build decided, where the boards say nothing:

- Secrets (card #3) is a topic of its own, between iPhone and iPad and Shortcuts, while its plugin is installed: its design (`design/features/secrets/rules.md`) is a whole page with tabs and a list, and an agent's request opens it. The plugin draws that whole page, so it has the plugin's own keys: ⇥ or → goes into its list, ⎋ or ← comes back to the page list.
- Privacy (card #11) is a topic of its own, between Secrets and Shortcuts, while the `metrics` plugin is installed: one switch, two folds that show what is sent, and the row of the speed report while the report is on (`docs/metrics.md` § Settings › Privacy).
- A search that is the start of a plugin's name shows the plugin before the shortcuts.
- The form of a resource limit is a `sheet` at the root of the plugin's tree and is drawn at the end of its group: the core refuses a sheet inside another node.
- ↩ on a segmented control goes to the next choice; ↑ ↓ change a focused stepper or segmented control.
- The switches of VS Code and lazygit are on Plugins only.
- Interrupt by voice is named in the summary of its group only when nothing else in it is on.
- The caption of Colour names a colour only when another Mac has it.

## Ruling of 28 Nov 2026

Ruling by Claude Design on the canvas "Clubmate · settings" (page final). The user picked against round 1 with the words "Я согласен со всем" and took the designer's pick on every question. Brief: `design/settings-brief/`.

The user's pain: the Settings window "looks very ugly", there is no way to rename the Mac (it exists, hidden under Remote → This Mac), and no way to change the hotkeys.

### Picks

1. **Q1 look → A "Mate form".** The same sidebar + page window, redrawn in the main window's language: flat, monospace, one accent, one header row on every page; 800×600 fixed (was 720×560); plugin rows stay in the sidebar without dots (only "off" or a "failed" badge).
2. **Q2 This Mac → a row at the top of the sidebar.** "‹Mac name› · This Mac" in the Mac's colour, above General; it opens the This Mac page (Name, Colour, Title bar, where it shows, a pointer to Remote). Remote keeps one pointer row back to it.
3. **Q3 hotkeys → a shortcut editor in Shortcuts.** Every changeable key cap is a button you click to record; macOS keys and standard keys are locked rows; "↺ old key" marks and resets a change; "All · Changed N" filter, Reset all…, By key search; a conflict opens a card under the row (Replace ⏎ / Cancel ⎋); Neovim and Ghostty stay pointers in a footer.

## Boards

PNG next to each `.dc.html`; all on one page in `boards.html` (config `design/settings-brief/final.json`); the boards need `st.css` (canvas asset `/_blob/8ce951f841f27fc71e1c499bf93a9985`) and cm.css.

| Board | Shows |
|---|---|
| `final-General` | General, Mate dark: This Mac row on top, Appearance, Editors, VS Code "off" |
| `final-Agents` | a plugin page, Mate light: header (icon, name, version, Restart, switch), sections New sessions, Review gate, Resources |
| `final-ThisMac` | This Mac, Mate dark: Name and colour, Where it shows, Devices pointer |
| `final-Shortcuts` | Shortcuts idle, Mate dark: changed keys, hover row, locked macOS keys, standard key rows, footer |
| `final-Shortcuts-states` | the conflict card in the window; recording, refused key, reset one, Reset all… alert beside it |
| `final-Rules` | this ruling as a board, with tokens |
| `rounds/r1-*` | round 1 as the user saw it (`design/settings-brief/round-1.html`): A General, A Agents light, B Plugins list, This Mac with options a/b/c, keys idle, keys recording |

## Window

- 800 × 600 pt, fixed, not resizable. Sidebar 200 + page. Full-height sidebar, traffic lights over it, no title text.
- Font: the Interface font from General (default JetBrains Mono 12). Body 12/20, caption 11/16, title 13 semibold. No SF.
- Theme: Mate dark or Mate light, following macOS (token table on `final-Rules` § 6; nothing tuned by hand).
- The page scrolls under a fixed header; the sidebar does not scroll at 600 pt.

## Sidebar

- 200 wide, surface-1, 1 pt border right, padding 0 8 8. Lights row 38 tall.
- This Mac row: first, always. 44 tall, radius 6; avatar 28×28 radius 7, identity colour at 18 % fill, Mac icon 16 in the identity colour; name in fg (tail-truncates), "This Mac" caption muted under it; 6 below.
- Items: General, Shortcuts, section label "Plugins" (caption muted, 22 tall), every plugin A–Z. Rows 24, radius 5, padding 0 8, icon 14 muted, gap 8.
- Selected: accent 20 % fill + 2 pt accent bar on the left; icon goes fg. Not system blue. Hover: fg 6 % overlay.
- Plugin state: running shows nothing; off shows "off" caption muted at the row end; failed shows a danger badge "failed".

## Page header (38 tall, in line with the lights, 1 pt border under, padding 0 14 0 20, gap 8, icon 16)

| Page | Content |
|---|---|
| General | gear (muted) · "General" |
| Shortcuts | ⌘ · "Shortcuts" · "N changed" caption muted · spacer · Reset all… (ghost, small); count and button only when N ≥ 1 |
| This Mac | Mac icon in the identity colour · the Mac's name · "This Mac" caption muted |
| Plugin running | icon · name · "id 0.1.0" caption muted · no badge (the switch says it) · spacer · Restart (ghost) · on/off switch last |
| Plugin failed | as running, with a danger badge "failed" after the version, Restart a secondary button |
| Plugin off | icon muted, no badge, no Restart; only the switch |

## Page body

- Padding 18 top, 20 sides and bottom. Groups 24 apart. Section label: caption 11/16 muted, sentence case, 8 above its rows. No card, no hairline.
- Label column 152 wide, text-2, centred on the 24 pt control line; 16 to the control; rows 12 apart.
- The control sits right after the label column, left-aligned, never pinned to the far right. Caption under the control, 3 below, muted, one sentence, two lines at most.
- Read-only value: plain text-2, plus a button if it can be edited. Nothing to do: hide the control and say the state in text (no disabled buttons). Values are never in accent.

## Controls

Switch 26×16 (knob 12; on: accent); select button 24 tall, surface-2, border-strong, native menu; stepper 24 tall "− value +"; segmented 24 tall, selected segment accent 20 %; text field 24 tall, sunken bg, focus = accent border + 3 pt halo; buttons secondary / ghost / primary (accent, only in the conflict card) / danger outline; colour swatch 20 round, selected = ring + white check, used by another Mac = 8 pt muted dot; key cap 20 tall, min 36, radius 4, surface-2, border-strong (fixed: no border, muted, lock 12 before it).

## This Mac page and Remote

- This Mac page: Name and colour (Name field, Colour swatches, Title bar switch) · Where it shows (the Mac workspace pill, the iPhone notification preview) · Devices ("Pair and remove iPhones and iPads in Remote", Open Remote ›).
- Remote: its "This Mac" section moves to the This Mac page. Remote keeps one row at its top, "This Mac · ● ‹name› · Change in This Mac ›", which selects the sidebar row. Allow companion devices, Pair Device… and Devices stay in Remote.

## Shortcut editor

- **Rows:** 26 tall, radius 5. Columns: action (fills, tail-truncates) · Where 92 (caption muted) · keys 168 (right-aligned). Groups: App · menu commands, then each plugin ("Cron · plugin"), then Standard keys.
- **Can change:** app menu commands and every key a plugin declares. The cap is a button: click it, or ⏎ on the focused row; hover shows "click to change". An action holds two keys at most; hover shows a ghost + while there is room.
- **Where:** everywhere · a pane ("cron detail") · a context (composer, transcript, lists, trees, focused pane) · "macOS" for fixed keys.
- **Fixed macOS keys:** ⌘Q, ⌘W, ⌘H, ⌥⌘H, ⌘M, ⌘, (Settings), ⌃⌘F, ⌘`, and the edit keys ⌘C ⌘X ⌘V ⌘A ⌘Z ⇧⌘Z. Row in text-2, lock, muted keys, no cap border.
- **Standard keys:** one fixed row per group under the label "Standard keys · the same in every pane" (with the lock): Move · open · back (↑↓ j k, ⏎, ⎋), Fold · unfold (← → h l), and the pane keys (see Open 1).
- **Recording:** the cap becomes a field (accent border + halo, "Type a key…", min 96); the row gets the focus ring and shows "was ⌘K"; caption "⎋ cancel · ⌫ no key · click elsewhere keeps ⌘K". The first key with its modifiers ends recording.
- **Plain letters:** only for pane and context keys. A key for everywhere needs ⌘ or ⌃, or is an F-key.
- **Refused:** recording stays open; one danger caption: "⌘Q quits Clubmate (macOS). Press another key." · "↓ moves the selection in every pane. Press another key." · "A key that works everywhere needs ⌘ or ⌃. Press another key."
- **Conflict:** the same key where both can fire (everywhere vs anything, or the same pane or context). The new cap gets a warning ring; a card under the row: "⌘B is already Toggle Chat (everywhere).", "Replace gives it to Command Palette; Toggle Chat is left without a key.", Replace ⏎ (primary) and Cancel ⎋. The other row shows "loses ⌘B on Replace" in warning ink. Cancel puts the old key back. Not a conflict: the same key in two places that never fire together.
- **Ghostty:** a key the Ghostty config also binds gets a warning caption "Ghostty also binds ⌃⌘S.", not a block.
- **Saving:** at once, no Save button; menus show the new key immediately.
- **Changed mark and reset one:** a ghost button "↺ old key" before the cap, no colour on the row; click resets at once; if the default is now taken, the conflict card opens.
- **Reset all…:** in the header only when something is changed; alert "Reset 3 changed keys?" naming the actions, Cancel ⎋ and "Reset 3 keys" (danger).
- **Filter and search:** segmented "All · Changed N" beside the search (gone at N = 0); "Search actions", / focuses it, matches action and Where; By key records one key and lists every action using it, fixed rows included; ⎋ leaves.
- **Footer:** always visible under the list, 1 pt border above: "Terminal and editor keys live in their own config." · "Neovim keys · leader ," ↗ · "Ghostty" ↗; they open the key docs as today; those keys are not in the list and cannot be rebound here.

## Open (for the build)

1. The Rules board lists "Next pane (⌃h ⌃l, ⌘[ ⌘])" as a fixed standard row. On the Mac ⌘[ and ⌘] are Agents keys (back from a run or aside, step to an aside; `docs/shortcuts.md` § Plugin buttons, § Asides), not a pane switch: the build takes the standard rows from `docs/shortcuts.md`, not from the board.
2. The fixed macOS key list was written by the designer; the build checks it against the app's menu (`ClubmateKit/Shortcuts.swift`, `AppShortcuts.groups`) before it locks a key.
3. Rebinding is a Mac Settings feature; the Companion's iPad hardware keys were not part of the brief and stay fixed.
4. Made-up examples on the boards: Cron rows, the three changed keys, "voice 0.1.0" and "vscode 0.1.0".
5. The new window pattern (settings sidebar, page header, label column, key cap button) goes into `.claude/skills/clubmate-ui/references/design-language.md` as a named step of the build; board `Mac-Settings-Remote` in `design/system/language/source/` is replaced by `final-ThisMac` (backlog #133).
