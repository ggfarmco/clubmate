# Factory pages list and board, iPhone and iPad

Source: `plugins/factory/view_board.go`, `view_boardmenu.go`, `docs/factory.md` § Screen ("Board menu", "Board page").

| Today | Place |
|---|---|
| Search (Filter boards) | pages list |
| Needs you, Daily retro, boards with "N working", New board | pages list |
| New Card (+) | top of the list, or the Board header when the list is hidden. Add card closes the sheet and pushes the result. Back returns to the source |
| Board · Team · Workflow · Journal | under the header. Each tab replaces the current view locally and opens its saved copy offline |
| No cards yet, on an empty board | board |
| Columns, including rails for empty columns and Done | Rails use 44 pt. Open columns share the remaining width when each gets at least 260 pt. Otherwise they use 320 pt, limited by the viewport. Gaps are 8 pt. Each column scrolls independently under fixed board tabs. Back and changes in window width keep expanded columns and the visible cards |
| Open a tile | Ordinary cards open locally, including saved copies offline. A gate opens through its specific decision request |
| Blocked: Stuck and Waiting for a card when both kinds occur | board |
| Board •••: Cards from automation (tick and limit), Change the board, Merge settings, Branches, Check the change, Export, Switch it off | ••• of all four views |

On iPhone and iPad, the board reads boardColumn children directly. The client includes this type when it connects. A tap on a rail expands its column. A tap on a tile opens its card. Back returns to the board.

On Mac, iPhone and iPad the board capability includes its column children. On reconnect, a saved board with fallback labels gets the actual columns. Open a tile, choose On the board, then open a second tile. Each card shows its own thread.

## For a person who is not the owner

| State | What the board shows |
|---|---|
| A card whose agent asked people | "Waits for ‹name› and ‹name›" in its own column, no warning colour, also for the owner |
| Column Needs you | Only cards that wait for the reader. A card that waits for somebody else stays in its own column with "waits for ‹name›" and no warning colour |
| No right to change boards | ••• has no automation, export or Switch it off; Observer has no New card |
| Boards in the list | Only those the reader may see |
