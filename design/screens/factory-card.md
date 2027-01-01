# Factory card, its gate and Timeline, iPhone and iPad

Source: `plugins/factory/view_card.go` (`cardHeader`), `view_attach.go`, `docs/factory.md` § Screen.

| Today | Place |
|---|---|
| Number, state, title, board | header and scrolling title. The tab bar stays hidden on the card and gate |
| Description: its first paragraph, at most 3 lines, with an arrow; a tap opens the full text with Accept when. Only Accept when is there: the row says "Accept when". No text and no conditions: no row | under the title; under the question or the reason while the card needs you or is stuck |
| Review changes: opens the page Review changes (`factory.changes`) on the device, while the folder of the card's own worktree is on the disk. Never "Open ‹editor›" for such a card | ••• |
| **A landed part or card whose folder is gone**: no "Review changes" on iPhone and iPad; on the Mac the button opens the editor, as R does | ••• |
| Open in Agents, Timeline | ••• |
| Move, Edit, Priority, Wait for a card | ••• |
| Move → Why (optional) | The focused field and caret stay above the keyboard when the connection notice appears, changes height or disappears. Offline, Move is disabled. Reconnecting keeps the draft until the user presses Move. |
| Save refuses an old edit or wait list and leaves the draft on the device | Edit and Change |
| Attach (search wiki pages, cards and tasks), Copy link (not on a part) | ••• |
| Revert, Won't do; Leave out on a part (a part has no Priority or Won't do, and no Move here); Bring back only on an eligible Won’t do card (not Done, not a deleted task) | ••• / state block |
| Move on a part: only while its step waits for you ("The ‹step› step is yours…") and no agent asks. The form has the steps of the part without Done; the landing is there only when an agent can land the part | question block; key S |
| Question: options, Other, Next, Send, Ask in a doc | body. Typing in Other enables Send. The answer goes to the question shown when typing started. |
| Open card or Cancel in Send back | The gate handles both links. Cancel returns to the same gate. |
| Gate: Open to approve, Discuss / Open discussion, Send back | body and gate page |
| Send back shows all return steps. Picking one keeps the reason. The discussion note fills the field only for the revision that opened the form | gate page |
| Doc states: Undo and Send now for 5 s, Ask again, Answer here | body |
| Documents, Decisions, Description, route and time (All steps), thread field | At 1116 pt of page width, the steps, Timeline, Documents, Decisions and Description scroll separately in a 320 pt column on the right. Smaller windows and accessibility text keep one column. A row that opens a page has an arrow. The thread field stays at the bottom. For an open question, iPhone replaces the field with answer controls. iPad keeps both. The arrow sends only the thread comment |
| One row Timeline, under the row of the steps | body |
| About this card: the facts of a part; not there without facts | bottom |
| Thread on the card: Show all on a long post; Documents: Show N more files / Show all files and versions | body |
| Opinions, Parts, Attached to (a tap opens the place, its menu has Detach), the pull request block | body, only when there is one |
| Questions to people, Take back, "Waits for ‹name›", the list after @ and the line over the field: as on the Mac, `factory-card-mac.md` | body, thread field |
| Timeline: All entries / Moves only, Show earlier / Show later, Ask / Ask again / Ask someone else | page |

## Reading decisions offline

The saved card includes the reasons, answers and rejected options for all
decisions. Show more, Show less and opening a row work on this device.
The open row and list length survive restart. The address and the Post to
thread draft stay the same.

On iPhone and iPad a restored comment in Write to thread keeps that card in front when a question arrives at launch. Sending or clearing the comment releases the hold. A comment on another card does not hold this page.

## For a person who is not the owner

The same as on the Mac: `factory-card-mac.md` § For a person who is not the owner. The decision page of another person's gate has no buttons at the bottom; Ask in thread stays in the page.

- Write to thread: @ opens the list of people and agents; the lines under it say who gets a notification.
- "Make this gate apply" has the usual margin of the page on iPhone and iPad.
- Attach and Detach are only there for the owner; Open to approve only for a person who may decide that gate.
- A card that a person took by hand: "‹name› took this card by hand and moves it when it is done."
