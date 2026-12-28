# Factory home (list of pages), Mac, iPhone and iPad

Source: `plugins/factory/view_board.go` (`homeTree`, `stuckCards`), `view_share.go` (`boardLists`), `view_day.go` (`dayRow`), `plugins/factory/plugin.json`; `docs/factory.md` § Screen.

‹…› is a value. On the Mac it is the sidebar of Factory, on the iPhone the first page of the Factory tab, on the iPad the sidebar of the tab.

| Today | Place |
|---|---|
| Mac board and New card | Open the board from its row. The plus button opens the form over that board. Esc returns there. Changing sections and coming back keeps the cancelled form closed. |
| Mac sidebar with no boards | Needs you, the Boards heading, New board and Open a team link keep their order and keyboard controls. The board filter stays with the list of boards. |
| Filter cards: it filters the boards on the client while you type | at the list of boards |
| Factory title after scrolling | On a narrow iPhone with large text the workspace name can shorten to keep Factory visible. The menu shows the full name. |
| New card (+), only when the workspace has a board | iPhone and iPad at the top. Add card closes the sheet. Back from the new card returns to the previous page, including a board open beside the iPad list |
| New card (+ or ⌘N) opens a sheet for the board on screen. Esc closes it and leaves the same page open | Mac sidebar header |
| Needs you, with the count in amber; no count at zero. It is always there | first row |
| Stuck, with the count in red; only while a card is stuck. It opens Needs you at the stuck cards | Mac: under Needs you. iPhone and iPad: no row, the cards are in Needs you |
| Daily retro, with its news ("asks you", "‹n› notes"…); only while there is news | under Needs you |
| "Boards" | section title |
| One row for each board of this Mac, by title; it opens the Board view | under Boards |
| "‹n› working" beside a board that has cards at work | iPhone, iPad |
| New board opens a sheet on the Mac | after the boards |
| Open a team link opens a sheet on the Mac | after New board |
| Restore a board removed from this Mac | In Open a team link, find the board below the link field and click “Show it in the list again”. The board returns to the sidebar. |
| One section for each team server, "‹server›", by address | end of the list |
| A board of this Mac on that server; "does not run on this Mac" under it when another Mac runs it | section of the server |
| A board of another person: "‹owner›’s board", "waits for the owner" (clock), "the request is closed", "not open for you any more" | section of the server |
| Move a board here…, on the first server that has no board, while a board of this Mac can move | section of the server |
| A board that the owner took from the list ("forgotten") is not shown | – |
| The mark of the open page: Team, Workflow, Journal and a page opened from them mark the row of the board. The client marks it from the page it has open | Mac, iPad |
| Activity ring and dot of a page that asks the user | row |
| With no board: Needs you, Boards (empty), New board, Open a team link; on the iPhone the plain list, without the phone order | list |
| First page when nothing was open: Needs you | Mac, iPad |

No badge, menu, drag or manual order on a row.

On iPhone and iPad, reopen the app while New card is open. The sheet returns over the same home page or board with its own draft, including offline. Add card needs a connection. After creation the sheet stays closed.
