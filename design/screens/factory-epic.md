# Page of an epic, Mac, iPhone and iPad

Source: `plugins/factory/view_epic.go` (`epicView`, `epicHeader`, `epicLink`), `rules_epic.go` (`epicCount`, `epicState`), `view_cut.go` (`epicLands`), `view_epic_add.go` (`addCardForm`), `epic_close.go` (`endEpicForm`); both sheets are the route `factory.epic-form`. Approved design: `design/features/factory-epics`.

‹…› is a value.

| Today | Place |
|---|---|
| "#‹n›", state (Needs you, In progress, Checking, Stuck, Done, Won't do), title, "Epic · ‹board›" | header |
| •••: Open in Agents while the epic has a session, Timeline, Edit, Attach, Copy link, Won't do while it is open | header |
| First lines of the request. The full text and Accept when open from the row Description on the Mac and from the text itself on the iPhone and the iPad | body |
| The form of Edit, or of Attach on the Mac. Attach is a page of its own with touch | under the request |
| Stuck: the reason of git and Try again, and no Add card while there is no branch | body |
| The question of the epic itself, with Decide or Open in Agents; while it is checked, who works on it | body |
| "Done"; Won't do with who closed it and Bring back | body |
| Result of an epic that is done: the words of its end check, or with a shared branch the words of Accept and land about what changed. With no words: the row of Accept and land, a press opens it | body |
| While Clubmate makes an approved epic, a line with no branch name and no reason of git: "Making the shared branch", after a refusal of git "The shared branch was not made. Trying again", then "Making the cards" | body |
| "‹n› of ‹m› cards done · ‹k› skipped", at the right edge Add card for a person who may act on the board and while the epic is open and has its branch | body |
| "Shared branch · ‹branch› → ‹base›" or "Each card in ‹base›"; without the right to read the work "Shared branch" or "Each card by itself" | under the count |
| Needs you, In progress, Stuck, Waiting, Done (folded), Skipped, each with its count. A row has the number, the whole title and: the question, the worker and the step, the reason, "Waits for #‹n›", or why it was skipped. A card that is out of rounds stands under Needs you, not under Stuck. A press opens the card, which has its question first when one waits | body |
| Documents · ‹n›, Decisions · ‹n›, both folded; Attached to | body |
| Thread · ‹n› as on a card, with Take back, Ask again and Ask someone else under your own question; Open timeline on the Mac | body |
| Time and cost: a line for each card ("#‹n›", at the right "‹time› · ‹cost›"), Planning and checks when somebody worked on them, Total, then "Cost at API rates". A missing number is a word: "Not started", "less than 1 min", "No usage reported yet" while the card is open, "Usage not recorded" after it, "at least ‹cost›" when a part is missing. Then the cost stands on a second line, since the column of the Mac is narrow. With no cost known at all, the word stands once, in place of "Cost at API rates". Only with the right to read the work and when something is spent | column at the right on the Mac, else a fold at the end |
| Write to thread, also on a closed epic | foot |
| Add card, a sheet: "Epic #‹n› · ‹title› · ‹board›", tabs New card (Title, Text, Add card ⌘↩) and Existing card. One Cancel in each state of the sheet: on the Mac beside Add card, or alone at the bottom on Existing card and when the epic takes no cards; with touch below the form | form over the page |
| Existing card: Search cards; the open cards that the reader sees, with their state, and the board when it is another one. A press adds the card and closes the sheet. Under "Unavailable" the cards that can not join, each with the reason. A card that merges elsewhere: "It merges into ‹branch›, and this epic lands in ‹branch›. Change Merge into in Edit of the card first"; after its code started "Its code already started from ‹branch›, so its branch can no longer change, and this epic lands in ‹branch›". Without the right to read the work both name no branch | tab of Add card |
| Add card when the epic takes no cards, also while the pull request of Accept and land is open: only the reason | form over the page |
| Won't do, a sheet, also from Accept and land: "Stop work on epic #‹n›?", "‹title› and these ‹m› open cards will close as Won't do. The branch ‹branch› will stay in git.", the open cards with number and whole title, Cancel, Stop and close. Without the right to read the work "The shared branch" has no name. With no open card only the sentence | form over the page |
| Keys: esc closes a form, then goes back; t writes to the thread; ⇧L copies the link | page |

Decide opens the acceptance of a card (`factory-card-mac.md`) with the question of the epic, the cards to add and "Close the epic as it is"; its ••• has Timeline and no Details, Move, Edit or Priority.

An old address of the card of an epic opens this page.

## Left as it is

The state of a card stands at the right edge of its row, as in every list of the Mac. Another place in this list alone would make it unlike the others.
