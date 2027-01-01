# Factory pages list and board, Mac, iPhone and iPad

Source: `plugins/factory/view_board.go`, `view_boardmenu.go`, `rules_tile.go`, `view_lands.go`; `client/Clubmate/SDUI/BoardNodeView.swift`, `client/Companion/SDUI/BoardNode.swift`; `docs/factory.md` § Screen ("Board menu", "Board page"), `docs/shortcuts.md`. Design of the tile: `design/features/factory-card-simple/`.

| Today | Place |
|---|---|
| Search (Filter boards) | pages list |
| Needs you, Daily retro, boards with "N working", New board | pages list |
| New Card (+) | top of the list, or the Board header when the list is hidden. Add card closes the sheet and pushes the result. Back returns to the source |
| Board · Team · Workflow · Journal | in the line of the title on the Mac, on all four pages; under the header on the iPhone and the iPad. Each tab replaces the current view locally and opens its saved copy offline |
| No cards yet, on an empty board | board |
| Columns, including rails for empty columns and Done | Rails use 44 pt. Open columns share the remaining width when each gets at least 260 pt. Otherwise they use 320 pt, limited by the viewport. Gaps are 8 pt. Each column scrolls independently under fixed board tabs. Back and changes in window width keep expanded columns and the visible cards |
| Open a tile | A card opens locally, including saved copies offline, also while it waits for an approval |
| Blocked: Stuck and Waiting for a card when both kinds occur | board |
| Board •••: Cards from automation (tick and limit), Change the board, Merge settings, Branches, Check the change, Export, Switch it off | ••• of all four views |

## Tile and column

‹…› is a value.

| Today | Place |
|---|---|
| The title; the question while the card needs the reader, in amber, and the reason while it is stuck, in red, with the muted title under it | first on the tile |
| "#‹n›" and "Epic #‹n›": the epic is a link of its own; a card with no epic has no gap there | second line |
| The name of the agent with the icon of a chat: a press opens its session, also a closed one that can be read. Plain text with no session or with no right to read it | second line, at the right |
| The stage, where the column does not say it (Needs you, Blocked) | second line, at the right |
| The rest of the tile opens the card. No button Answer, Decide or Open | tile |
| One line more at most: a mark ("decided for you", "skipped by hand", "draft"), the count of experts, the state of the pull request, "merges into ‹branch›", "runs on ‹Mac›" | last on the tile |
| Tooltip: the question, the step, marks, notes, who brought the card | Mac |
| A screen reader gets one element for the tile, with the actions Open session and Open Epic | iPhone, iPad |
| Groups "Stuck" and "On the way" | column of the merge |
| "GitHub not read since ‹time›" with Check now | above the board on the Mac; note of the column on iPhone and iPad |
| "‹n› more" over 100 cards; "No cards" in an opened empty rail | column |
| H J K L move the cursor, ↩ opens, [ and ] change the board, I opens Needs you, ⇧B ⇧W ⇧T ⇧J change the view | Mac |

On iPhone and iPad, the board reads boardColumn children directly. The client includes this type when it connects. A tap on a rail expands its column. A tap on a tile opens its card. Back returns to the board.

On Mac, iPhone and iPad the board capability includes its column children. On reconnect, a saved board with fallback labels gets the actual columns. Open a tile, choose On the board, then open a second tile. Each card shows its own thread.

## For a person who is not the owner

| State | What the board shows |
|---|---|
| A card whose agent asked people | "Waits for ‹name› and ‹name›" in its own column, no warning colour, also for the owner |
| Column Needs you | Only cards that wait for the reader. A card that waits for somebody else stays in its own column with "waits for ‹name›" and no warning colour |
| No right to change boards | ••• has no automation, export or Switch it off; Observer has no New card |
| Boards in the list | Only those the reader may see |
