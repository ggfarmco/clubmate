# Epics, Mac, iPhone and iPad

Source: `plugins/factory/view_epics.go`, `rules_epic.go` (`epicGroup`, `epicState`, `epicCount`), `plugins/factory/plugin.json` (`factory.epics`). Opened from the row Epics of `factory-home.md`. The decisions are in `design/features/factory-epics/rules.md`.

‹…› is a value. The plugin gives the groups, the numbers and the words.

| Today | Place |
|---|---|
| "Epics" | title |
| Groups with their number, "Needs you · ‹n›" in amber, "In progress · ‹n›", "Checking · ‹n›"; a group with no epic is not there. Inside a group by number | list |
| "Done · ‹n›", folded at first; a press opens and folds it, and the device keeps that. The epic that ended last is first. Epics closed as won't do are here too | last group |
| "Epic #‹n› · ‹title›", whole | first line of an epic |
| "‹board› · ‹done› of ‹all› cards done"; no count before the first card is made; "Won't do" after it for such an epic | under the title |
| The question of the epic itself, or "#‹n› · ‹question›" of its card, with an amber icon; only questions that wait for the reader | line under the epic |
| "‹agent› · #‹n› ‹title›", whole, for each card at work | line under the epic |
| "Stuck · #‹n› ‹title›", whole, with a red icon; for an epic whose branch was not made "Stuck" and the reason of git | line under the epic |
| "Analyst · ‹live line›", else what it does, while the whole is checked | line under the epic |
| While an approved epic is made: "Making the shared branch", "The shared branch was not made. Trying again" or "Making the cards", as on its page | line under the epic |
| The result of a closed epic (with a shared branch the words of Accept and land), or "#‹n› Accept and land" when it has no words, or why it was closed with nothing done | line under the epic |
| A press on any line opens the page of the epic | epic |
| "No epics yet" with one sentence about when a card becomes an epic | empty page |

An epic of a board that the reader does not see is not listed and not counted. There is no filter, menu or button on this page.

In Needs you a list of cards that waits for an answer has in the pane at the right on the Mac the question, the way to land with its reason, "‹n› start now · ‹m› wait" and Decide. A stuck epic has the whole reason, Try again and Open epic there.

## Left as it is

- No lines between the epics: the lists of the Mac have none, and a change of one list would make it unlike the others.
- A card with no changes of its own that stays on Merge was seen once. The cause is in the merge with git, not in the epics, so it is a task of its own in the backlog (#2983).
