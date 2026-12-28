# Factory pages list and board, iPhone and iPad

Source: `plugins/factory/view_board.go`, `view_boardmenu.go`, `docs/factory.md` § Screen ("Board menu", "Board page").

| Today | Place |
|---|---|
| Search (Filter cards) | pages list |
| Needs you, Daily retro, boards with "N working", New board, Open a team link | pages list |
| New Card (+) | top of the list, or the Board header when the list is hidden. Add card closes the sheet and pushes the result. Back returns to the source |
| Board · Team · Workflow · Journal | under the header. Each tab replaces the current view locally and opens its saved copy offline |
| No cards yet, on an empty board | board |
| Columns, including rails for empty columns and Done | Rails use 44 pt. Open columns share the remaining width when each gets at least 260 pt. Otherwise they use 320 pt, limited by the viewport. Gaps are 8 pt. Each column scrolls independently under fixed board tabs. Back and changes in window width keep expanded columns and the visible cards |
| Open a tile | Ordinary cards open locally, including saved copies offline. A gate opens through its specific decision request |
| Blocked: Stuck and Waiting for a card when both kinds occur | board |
| Board •••: Cards from automation (tick and limit), Change the board, Merge settings, Branches, Check the change, Invite a person, Export, Switch it off | ••• of all four views |

On iPhone and iPad, the board reads boardColumn children directly. The client includes this type when it connects. A tap on a rail expands its column. A tap on a tile opens its card. Back returns to the board.

On Mac, iPhone and iPad the board capability includes its column children. On reconnect, a saved board with fallback labels gets the actual columns. Open a tile, choose On the board, then open a second tile. Each card shows its own thread.
