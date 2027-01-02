# Factory card, its Details and Timeline, iPhone and iPad

Source: `plugins/factory/{view_card_page,view_card_accept,view_card_details,view_card_menu}.go`, `view_attach.go`, `changes.go`; `client/Companion/SDUI/{CardNodes,DecisionNode,DecisionFoot,PageFoot,PageFrame}.swift`; `docs/factory.md` § Screen, `docs/shortcuts.md`. Design: `design/features/factory-card-simple/`.

| Today | Place |
|---|---|
| "#‹n›", "Epic #‹n›" (a link), under it the state and the name of the board; •••. Opened from another section: "Factory · ‹workspace›" under the state, which takes no height, so the title stands at the same place with and without it, also on the page of an epic | bar, at the left. The tab bar stays hidden on the card |
| Title, whole. Under it What, Why and How, each at most 160 characters. A card without them: the first paragraph of its text, at most 3 lines, with an arrow; a paragraph that ends with a colon takes the next one with it; a tap opens the full text with Accept when. Only Accept when is there: the row says "Accept when". No text and no conditions: no row | page |
| Stages: one for each column of the board with a step, without Done: passed, skipped, now, ahead, "Round ‹n›" under the stage of now after a way back. At most as many in a row as fit; nine stages take two rows on iPhone | page |
| One sentence of now | page |
| The agent with "Open session ↗": the whole row opens the session, also a closed one that can be read. Plain text with no session or with no right. While an agent merges the card, the row names the agent that leads the merge; no row when its session is not known | page |
| Documents: the newest ones of the card; a tap opens the copy of Clubmate | page |
| Question: "‹agent› asks" with Open session, options, Other, Next, Send, Ask in a doc | one card at the top of the page, with its buttons. Send takes the width that Ask in a doc leaves. Typing in Other enables Send. The answer goes to the question shown when typing started |
| Doc states: Undo and Send now for 5 s, Ask again, Answer here | the same card |
| Stuck: the whole reason at each text size, Try again, Take it by hand, To the Analyst, Move; with a branch that is gone also Another branch or Branches | one card at the top of the page |
| An acceptance: the question, until when and who decides after that, then title, What, Why, How, What changed, Not done, After the merge, the pictures, Documents | page |
| Discuss or Open discussion, Review, and the button that approves | bottom, Liquid Glass; the page goes on under it. At the largest text one under the other, the main one first. On iPad Discuss and Review stand at the left and the main one at the right, in the width of the page |
| An open form (Discuss, Send back, Ask in thread) takes the place of these buttons. Send back shows all return steps, each under its own name ("Developer 2" for the second of two). Picking one keeps the reason. The discussion note fills the field only for the revision that opened the form | bottom |
| Review at an acceptance: the document that the gate asks about, or the page Review changes for the code. No button with neither | bottom |
| "‹n› files · +‹a› −‹b›" opens the list in its place: 8 files, then "Show ‹n› more files"; name, folder, lines, New, Deleted or Renamed. At an acceptance a tap opens the page Review changes at that file | beside What changed |
| "‹n› cards wait here", oldest first; a row opens that card | last on the page of an acceptance, only when more than one waits |
| The approval that a model made: who, when, Take it back or Revert | page |
| Done: "Merged into ‹branch›" in green with time and commit, What changed with the count of files, Not done, After the merge | in place of What, Why and How; a card whose last step told no result keeps them, or the first paragraph, above |
| Opinions, votes, the pull request, what the card waits for and who waits for it | page, only when there is one |
| Question to a person, Take back, "Waits for ‹name›", the list after @ and the line over the field: as on the Mac, `factory-card-mac.md` | page, thread field |
| Attach (search wiki pages, cards and tasks), Copy link (not on a part) | ••• |
| Details, Send back, Ask in thread, Open session, Review changes | ••• |
| Review changes: opens the page Review changes (`factory.changes`), while the folder of the card's own worktree is on the disk. **A landed part or card whose folder is gone** has none on iPhone and iPad; on the Mac the entry opens the editor, as R does | ••• |
| Move, Edit, Priority, Wait for a card | ••• |
| Move: the steps of the board, each under its own name → Why (optional) | The focused field and caret stay above the keyboard when the connection notice appears, changes height or disappears. Offline, Move is disabled. Reconnecting keeps the draft until the user presses Move. |
| Save refuses an old edit or wait list and leaves the draft on the device | Edit and Change |
| Revert, Won't do in red (on Accept and land of an epic it opens the sheet of the epic, `factory-epic.md`); none of them on a part, which is only read; Bring back only on an eligible Won’t do card (not Done, not a deleted task) | ••• / state block |
| The epic of the card, who added it, and the list of cards to approve: as on the Mac, `factory-card-mac.md` | bar, page |
| Review changes page: on the page of one file All changes at the margin of the page; the count of files and lines, then the whole diff as one text; "No changes"; the diff could not be read; only the beginning is shown | page |
| iPad keys of an acceptance: A, B, C, Q, V, R; the keys of the card as on the Mac. No key is printed | card |

## Details

One card of rows that open in place. Each device keeps which ones are open. A group with nothing in it is not there.

| Today | Place |
|---|---|
| "Details", "#‹n›", state, Epic; the title of the card | bar, top of the page |
| Parts: the number and title, the state, and only the columns with a number, each name above its column: "Lines planned" and "written" on iPad, "Lines written / plan" on iPhone; on a part About this card with Lines, Builds on, Needed by, Files | first |
| Decisions: a row opens the question, the answer, the reason, what was rejected | row with the count |
| Thread: the field Write to thread and the newest posts; Show all on a long post; Ask, Ask again, Ask someone else | row with the count |
| Timeline: the newest entries; All entries / Moves only, Show earlier / Show later open the page Timeline | row with the count |
| All steps: times, spend, the sessions of each step; Make this gate apply; On the board | row with the count of steps and the time |
| Description with Accept when | row |
| Attached to (a tap opens the place, its menu has Detach) | row with the count |
| All files and versions: each document with its versions, and what came of it | row with the count |

## Reading decisions offline

The saved card includes the reasons, answers and rejected options for all
decisions. Show more, Show less and opening a row work on this device.
The open row and list length survive restart. The address and the Post to
thread draft stay the same.

On iPhone and iPad a restored comment in Write to thread keeps that card in front when a question arrives at launch. Sending or clearing the comment releases the hold. A comment on another card does not hold this page.

## For a person who is not the owner

The same as on the Mac: `factory-card-mac.md` § For a person who is not the owner. The card at another person's gate has no buttons at the bottom; Ask in thread stays in •••.

- No name of a branch without the right Read code and sessions, as on the Mac.
- Write to thread: @ opens the list of people and agents; the lines under it say who gets a notification.
- "Make this gate apply" has the usual margin of the page on iPhone and iPad.
- Attach and Detach are only there for the owner; the button that approves only for a person who may decide that gate.
- A card that a person took by hand: "‹name› took this card by hand and moves it when it is done."
