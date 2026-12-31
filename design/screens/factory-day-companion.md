# Daily retro, iPhone and iPad

The Mac unfolds a decision in the day; the iPhone and the iPad open it as a page.

Source: `plugins/factory/view_day.go`, `room_day.go`, `view_day_talk.go`, `view_day_tidy.go`, `rules_day_words.go`, `view_profile.go`; `client/Companion/Plugins/Factory/FactoryNavigation.swift` (the kept place), `client/Companion/SDUI/PageFrame.swift`, `Collections.swift`; `docs/factory.md` § The pages of a day.

## The day

| Today | Place |
|---|---|
| "Daily retro", under it "‹day› · ‹n› cards" (or "only the cleanup") | header |
| Day picker; it replaces the page, so Back does not walk through days | top |
| Result in words; who did not answer; while it runs the stage and what comes later | top |
| "Agreed · ‹n›": check, title strong, "‹n› agents agreed · lesson for ‹roles› · backlog idea". A tap opens the page Decision. iPhone: › at the right; iPad: none | list |
| More than five in Agreed: four, then "Show ‹n› more problems" | end of Agreed |
| "Not agreed", "‹n› · nobody got a lesson": title; under it, always open, what each side wants and "Show discussion". A tap on the title opens Discussion | list |
| "Not discussed": title, card numbers. A tap opens Discussion | list |
| Memory cleanup: words, table, Undo or Run the cleanup | after the lists |
| "Show discussion" for the whole day | after the cleanup |
| "Stages, time and spend", "Agents": fold in place | end |
| "No daily retro yet"; "A part of this day could not be read. Open the page again."; a day older than 60 days has no texts and no discussion | page |

## The page Decision

In this order; a part without data is not there.

| Part | What |
|---|---|
| Header | "Decision", under it the day |
| Title | the problem, whole |
| Why | the cause, text with formatting |
| Decision | the chosen proposal |
| Agreed | one line for each agent: name, then its reason in muted ink (`proposed it`, a sentence, `#12, sent back, 14:20`). Then "Nobody else took part in the discussion." and "Decided without ‹roles›." |
| Lesson for ‹role› · ‹agents› | one for each lesson. "No agent has this as a lesson any more."; "Not given to ‹agents›: the memory is full." |
| Backlog idea #‹n› | text; "Not added: ‹reason›" |
| Cards | a list with card icon and `#N title`; a tap opens the card |
| Show discussion | opens Discussion of this problem; not for a day older than 60 days |

## Ways in and back

| From | Back |
|---|---|
| A row of Agreed | to the same day, at the same place, with "Show ‹n› more problems" as it was. The button and the swipe do the same |
| A card or Discussion opened from a decision | to the decision, then to the day |
| Profile of an agent, a lesson from a retro | opens the decision at once; Back returns to the profile |
| iPad | the pages stand beside the list; its picked row does not change |
