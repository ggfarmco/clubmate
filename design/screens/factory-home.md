# Factory home (list of pages), Mac, iPhone and iPad

Source: `plugins/factory/view_board.go` (`homeTree`, `stuckCards`, `boardLists`), `view_day.go` (`dayRow`), `view_epics.go` (`epicsEntry`), `plugins/factory/plugin.json`; `docs/factory.md` § Screen.

‹…› is a value. On the Mac it is the sidebar of Factory, on the iPhone the first page of the Factory tab, on the iPad the sidebar of the tab.

| Today | Place |
|---|---|
| Mac board and New card | Open the board from its row. The plus button opens the form over that board. Esc returns there. Changing sections and coming back keeps the cancelled form closed. |
| Mac sidebar with no boards | Needs you, the Boards heading, and New board keep their order and keyboard controls. The board filter stays with the list of boards. |
| Filter boards: it filters the boards on the client while you type. With no match the iPhone and the iPad show "No Results for “‹word›”" in place of all rows | at the list of boards |
| Factory title after scrolling | On a narrow iPhone with large text the workspace name can shorten to keep Factory visible. The menu shows the full name. |
| New card (+), only when the workspace has a board | iPhone and iPad at the top. Add card closes the sheet. Back from the new card returns to the previous page, including a board open beside the iPad list |
| New card (+, no key; ⌘N starts an agent session in home) opens a sheet for the board on screen; on a page with no board (Needs you) for an open board. No + when no board takes a card. Esc closes it and leaves the same page open | Mac sidebar header |
| Needs you, with the count in amber; no count at zero. It is always there | first row |
| Stuck, with the count in red; only while a card is stuck on a board where the reader may act. It opens Needs you at the stuck cards | Mac: under Needs you. iPhone and iPad: no row, the cards are in Needs you |
| Daily retro, with its news ("asks you", "‹n› notes"…); only while there is news. The day on the iPhone and the iPad: `factory-day-companion.md` | under Needs you |
| Epics, "‹n› active": the epics that are not closed, on the boards that the reader sees; no number when there is none. It is there when the reader has a board. It stays marked on the page of an epic and on a card opened from it. `factory-epics.md` | under Daily retro, over the boards |
| "Boards" | section title |
| One row for each board of this Mac, by title; it opens the Board view. It stays marked on Team, Workflow, Journal and a card opened from that board | under Boards |
| "‹n› working" beside a board that has cards at work | iPhone, iPad |
| New board opens a sheet; on the iPhone and the iPad with Cancel at the top left | after the boards |
| The mark of the open page: Team, Workflow, Journal and a page opened from them mark the row of the board. The client marks it from the page it has open | Mac, iPad |
| Activity ring and dot of a page that asks the user | row |
| With no board: Needs you, Boards (empty), New board; on the iPhone the plain list, without the phone order | list |
| First page when nothing was open: Needs you | Mac, iPad |

No badge, menu, drag or manual order on a row.

On iPhone and iPad Needs you with nothing in it, "Nothing waits for you" or "No card is stuck", is an icon and one line in the middle of the page.

On iPhone and iPad the sheet New card has Cancel and Add card in its bar and its title once. After a start of the app the sheet stays closed, and New card opens it with the draft that was left, including offline. Add card needs a connection. After creation the sheet stays closed.

A person who is not the owner sees only their boards, Needs you with their own count, New card only with a board that takes cards from them, New board only with the right to change all boards, and Daily retro only with Read code and sessions on all boards.
