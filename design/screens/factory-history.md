# Factory Journal, History, Time and cost, Mac

Source: `plugins/factory/view_journal.go`, `view_history.go`, `view_board_spend.go`, `rules_keys_rooms.go` (`journalActions`, `spendActions`), `history.go` (`boardHeader`, `boardViews`); `docs/factory.md` § Journal. The iPhone and iPad list is in `factory-journal.md`; rows below say where they differ.

‹…› is a value.

## Journal

| Today | Place |
|---|---|
| Title of the board, the ••• of the board (`factory-board.md`), Board · Team · Workflow · Journal | page header |
| "Journal" with "‹n› cards · last 30 days · ‹filter in words›"; no period while one card is picked | under the header |
| History, Filter | at the right of the title |
| Filter: a popover with a pointer, a part of the page with touch | Filter button |
| Events: Moves, Sent back, Decisions and questions, Merges, Posts, Retros, each with a tick; Posts and Retros start off; the last tick cannot go away | filter |
| Agent: All agents, You, each agent that has a line. Card: All cards, then at most 200 cards, newest first. Period: Last 7 days, Last 30 days, All time; not while one card is picked | filter |
| Clear the filter, only while something is filtered | end of the filter |
| Days as section titles; one row for each card with its last event: "#‹n›", title, "‹event› · ‹detail›" | list |
| A card that waits for the user or is stuck says so in place of the event, only with no filter | row |
| Time of the event, whole time, cost, "‹time› waited for you" | at the right of the row on the Mac, second line on the iPhone |
| One card picked: each event of the card is a row | list |
| Show ‹n› earlier cards, after 60 rows | end of the list |
| Click or ↩ opens the card; a retro line opens the retro | row |
| "No card has moved yet"; "Nothing here with this filter and period" | list |
| Keys: ↑ ↓ j k card, ↩ open, h History, f posts and retros, p period, ⇧B ⇧T ⇧W ⇧J views, ⌘N new card, esc board | page |

## History

| Today | Place |
|---|---|
| The same header; Time and cost, Show the cards, Filter | at the right of the title |
| The filter has no Events here | filter |
| Time on each step: one row for each step, one line for each card, at most the last cards that fit ("the last ‹n› cards of ‹m›"); breaks for long pauses, hours, days | body |
| Parts of a line: waited for you, work, waited for the limit, other pauses, no breakdown, sent back; only the kinds in the picture are in the legend | picture, legend |
| Hover or ← → on a visit: step, visit ‹k› of ‹n›, times, split, cost, share; ↩ or click opens the card | picture |
| Share · finished cards for each step; one card: Share of #‹n›, or its cost | right side of the picture |
| "No cards in the last 7 days", "No cards in the last 30 days", "No cards yet"; "Nothing here with this filter and period" | body |
| Keys: h and esc the cards, ← → visit, ↩ open, t Time and cost, p period, the views, ⌘N | page |

## Time and cost

| Today | Place |
|---|---|
| "Time and cost" with the period, or "#‹n›" for one card; the back crumb | page header |
| Total of the finished cards, by Planning, Code, Checks, Retro | top |
| "This week: ‹n›% of Claude’s limit on this board, ‹m›% in all." while the week is known | under the total |
| Table: Card, Time, Waited for you, Planning, Code, Checks, Retro, At API rates; period picker in its title | body |
| Last 8 finished cards; "‹n› earlier cards · included in the total" opens the rest, at most 60; "‹n› finished cards" is the total; then open cards, at most 40 | table |
| "Started before ‹day›" and "From ‹day›" where the way of counting changed | table |
| Repeat visits, Agents, Largest step | under the table |
| Notes: cards without a record, shares from a part of the cards, open cards without usage, daily retros that are not in the totals | end |
| One card: its total, split and notes in place of the table; "No usage yet", "No record" | body |
| No cards: the words of the period and the period picker | body |
| Keys: p period (not for one card), esc back | page |

## A shared board of another person

| Today | Place |
|---|---|
| Journal and History without costs and without a period: all lines that the owner's Mac sent; Time and cost is "Only the owner of the board sees its cost" | body |
| The state of the link ("Read only", no connection since ‹time›) | line under the header |
