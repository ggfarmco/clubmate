# Tab keys · brief

Canvas: https://claude.ai/artifact/Roo8yzSKFXyvYatSuiHHsr ("Clubmate · tab keys"), page `seed` (Today-Shots, SF-3, WCF-2, WCF-6), round on page `r1`.

## The ask (the user, 7 Dec 2026)

- «Хоткеи надо теперь передать cmd+1/2/3… теперь логичнее сделать для табов» — ⌘1…⌘9 go to tab N.
- «Ещё тоже надо подумать, что если там сайдбар свёрнут, а потом мы переключаем плагин, что происходит. И что потом, когда возвращаемся обратно в таб» — what happens when the sidebar is hidden and the user picks another plugin, and what the user sees on the return to a tab.
- The user chose "designer first" over a plain swap of the keys.

## Today

| Key | Does | Where |
|---|---|---|
| ⌘1…⌘9 | Nth plugin in dock order (More counted); keys to its tree; hidden sidebar or < 1000 pt: the tree as a drawer | `ShellRules.pickPlugin`, `WorkspaceUIStore.pickDock`, `AppShortcuts.dockSlot` |
| ⌥⌘1…⌥⌘9, ⌥⌘[ ⌥⌘] | Tab N; previous, next tab (wrap); hide the scratch pad first | `AppShortcuts.goToTab`, `ContainerRules.goToTab`, `ClubmateApp.swift:258` |
| ⌘T, ⇧⌘W | New tab (max 9), close tab | `Container/TabBar.swift` |
| ⌃⌘1…⌃⌘9 | Nth numbered session row (hold ⌃ ½ s shows digits) | `AgentsSessionKeys.swift` |
| ⌃⌘S | Sidebar of the picked plugin; drawer < 1000 pt | `WorkspaceUIStore.toggleSidebar` |
| iPad ⌘1…⌘4 | Companion tabs Agents · Backlog · Wiki · More (plugin tabs, not container tabs) | `client/Companion/App/AppKeys.swift` |

### State model (from the code)

- `pickedPlugin`: one per window (`WorkspaceUIStore`), stored.
- `sidebarHidden`: a map plugin → hidden, per window, stored. ⌃⌘S changes only the picked plugin's flag.
- `drawerOpen`: one per window, not stored. Opens on a plugin pick while that plugin is hidden; closes on a new plugin pick. A tab switch does not touch it.
- Tabs (`ContainerRules`) keep parts, the part with the keys and the scratch pad. They keep no sidebar state.

### Measured in the test app (7 Dec 2026, Dev build 19:03, 1280 × 800, `build/tab-keys-check/step.sh`)

| # | Start | Action | Sidebar after | Keys after |
|---|---|---|---|---|
| 1 | Agents shown | ⌃⌘S | Hidden; the dock goes with it; show button after the traffic lights | Part |
| 2 | Agents hidden | ⌘2 (nvim) | nvim sidebar **shown, docked** (nvim was not hidden) | nvim tree |
| 3 | nvim shown | ⌘3 (Terminals) | Terminals sidebar shown, docked | Terminals tree |
| 4 | Terminals shown | ⌘1 (Agents) | Agents tree as a **drawer** over the tab and the tab bar | Agents tree |
| 5 | Agents hidden, tab 1 | ⌘T, then ⌘3 | Terminals shown in tab 2 | Part, then tree |
| 6 | Terminals shown, tab 2 | ⌥⌘1 | Terminals still shown in tab 1 (per window) | Part |
| 7 | Terminals shown | ⌃⌘S, then ⌥⌘2 | Hidden in tab 2 too | Part |
| 8 | Agents hidden | ⌘1 (drawer), then ⌥⌘1 | **Drawer stays open** over the new tab | Part (accent edge), not the drawer |
| 9 | Row 8 | Esc | Drawer stays open | Part (empty part's filter) |

Findings:

- Hidden is per plugin, so "hide, then pick another plugin" brings a docked sidebar back (rows 2–3), and the first plugin comes back as a drawer (row 4). The same window can show the sidebar for one plugin and a drawer for another.
- The sidebar has no per-tab state: a tab switch shows the same plugin and the same hidden flag (rows 6–7).
- Defect: an open drawer survives a tab switch, without the keys, and Esc from the part does not close it (rows 8–9). Any direction fixes this.

Shots: `screens/today-1…5-*.jpg` (on the canvas as Today-Shots).

## Keys the directions can use (checked 7 Dec 2026 in `docs/shortcuts.md` and macOS)

| Key | State |
|---|---|
| ⌥⌘1…⌥⌘9 | Free after tabs move to ⌘1…⌘9; app menu key, shadows nvim/terminal mappings (none in the bundled nvim) |
| ⌃⌘1…⌃⌘9 | In use: session rows |
| ⇧⌘1…⇧⌘9 | Not free: ⇧⌘3 ⇧⌘4 ⇧⌘5 are macOS screenshots |
| ⌃1…⌃9 | macOS Mission Control "Switch to Desktop N" (on when the user has Spaces); in a terminal ⌃digit reaches the program; not used |
| ⌥1…⌥9 | ⌥1 ⌥2 ⌥3 answer cards; ⌥digit types a character (¡ ™ £) in text |
| ⇧⌘[ ⇧⌘] | Free; the Safari, Chrome and Ghostty keys for previous, next tab |
| ⌘0 | In use: font reset |

## Rules a direction must keep

- Mac and iPad parity (CLAUDE.md): the iPad Companion ⌘1–⌘4 are its plugin tabs. A direction says if they stay (the iPad has no container tabs) or change.
- Only the user moves things (shell rule 2). One place has the keys (rule 1).
- `docs/shortcuts.md` changes in the commit that rebinds a key.

## Round 1 (7 Dec 2026)

Canvas page `r1`, chat https://claude.ai/chat/5ba2253b-d7a9-410c-ad29-8786c4598fa0, ~16 min. Boards `r1/TK1-1…6`, page `round-1.html` (built from `round-1.json`).

- Shared by A, B, C: ⌘1…⌘8 tab N, ⌘9 the last tab; ⇧⌘[ ⇧⌘] previous, next tab (⌥⌘[ ⌥⌘] free); hidden no longer per plugin; the drawer closes on Esc, every tab switch, ⌘T, ⇧⌘W, ⌘J and a click outside; hold ⌘ ½ s: digit on the first glyph tile of each tab; iPad keeps ⌘1–⌘4.
- A · Window sidebar (designer's pick): one sidebar state per window; plugins on ⌥⌘1…⌥⌘9; a pick while hidden opens a drawer (as under 1000 pt); Esc or the same key closes it, ⌃⌘S docks it; hold ⌥⌘ shows digits on the dock.
- B · Tab sidebar: picked plugin and hidden flag per tab; the tab bar and parts jump 256 pt when two tabs differ; ⌘T copies the state of the tab in front.
- C · Fewer keys: no plugin keys (dock click, ⌘K); a pick always docks the sidebar.

Checked against `docs/shortcuts.md`: Esc in the drawer is marked "new" on TK1-1, but Esc from the tree or the empty search field closes the drawer today; the new part is Esc from the part and the tab-switch close. All other keys the boards add are free.

Designer's open questions: ⌘9 last tab or tab 9; ⌃⌘S with the drawer open docks it or closes it; ↩ on a drawer row closes the drawer (proposed yes); ⌃⌘1…⌃⌘9 while hidden open the session directly or the Agents drawer first; keep ⌥⌘[ ⌥⌘] one release as an alias; B: does ⌘T copy the sidebar state or start shown.
