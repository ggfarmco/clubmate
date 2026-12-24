# Card #55: attach a card, link a card. Architecture

Base: main 2e2c70335. Read from code and from a read-only copy of the stored data of 23 Dec; the app was not run.
The developer puts this file into `design/features/card-links/` in the branch. Do not copy it into the main checkout.

## Main decisions

1. **Factory is the only writer of an attachment.** One link = one storage key in Factory. Wiki, Backlog, Docs and the card page read it. Nothing goes into `.pages.json`, into a `Task` or into a `Card`.
2. **One snapshot, one event.** `factory.refs` gives a plugin all it draws (numbers, titles, state words, attached cards). `factory.refs.changed` says when to read it again. No plugin derives a state.
3. **One rule for a number in text**, in `pkg/docrender`. The transcript, Backlog, Wiki, Docs and the card page use it.
4. **A card link in HTML is a `<span data-card>`, not an `<a href>`.** The new `document.js` makes it a link. A store phone shows text. No check of the phone's version.

### Why Factory and not the place

| | Factory owns it | The place owns it (`.pages.json`, `Task`) |
|---|---|---|
| Rewrite, hand edit, restore of a page | nothing to protect | each write path must carry the field over |
| An older build | does not know the key, leaves it | the release and the dev app share the wiki folder; an older one decodes `Meta` and writes the WHOLE file, so one write drops the cards of ALL pages |
| Date, author, stale, Changes | not touched | needs its own commit or a commit with no row |
| Both sides agree | same key | two or three stores to join |
| Team board | never in a wire record | same |
| Factory is off | no cards shown; nothing could open them | stored title shown |
| The other build of Clubmate | link not visible | title and "cannot open" |

The last two rows are the price. See "Changes to the defaults".

## 1. Numbers in text

`pkg/docrender/tasks.go` becomes `numbers.go`.

- `Numbers(src) []Number{ID, Word}`: works on the parsed document. It joins the text of one block, puts a placeholder where code, a link or an image stands, and looks for the word before the number (the present `numberWords` pattern, moved from `plugins/agents/tasklinks.go`). `Word` is per number per text: none, card, task; both words count as none.
- `Pick(word, bare, hasTask, hasCard, cardsKnown) Kind` (pure): card, task or text.
- `Options.Number func(id int) (Target, bool)` replaces `Options.Task`. Its only user today is Backlog.

| Word | Result |
|---|---|
| card | the card; no card has it: the task, as `docs/agents.md` § Task links says now; the card list could not be read: text, never the task |
| task | the task, where the place can open tasks; else text |
| none | by place, below |

| Place | Bare #N |
|---|---|
| Transcript of a card session, card page | card, else task |
| Transcript of another session | task; text when a card has it too (as now) |
| Backlog description | task |
| Wiki, .md document | text |
| Card page of a watched team board | card of THAT board, else text. Never a task or a card of this Mac |

Wiki and documents have no task links today, so "after a card word: the task" gives text there.

Probe over 4273 real texts (55 card texts, 1749 posts, 2469 tasks):
- 444 numbers after a card word in tasks, all 444 are cards. No task written before the first card uses the words, so no old text changes its meaning.
- A number with BOTH words in one text: 1. So a decision per text is enough, and the native Markdown views can keep their map "digits → target".
- In 40 tasks the same number stands after "card" and also bare. I read 12: about 10 mean the card ("card #8 … #8 left the step"). Per text gives the card.
- One post says `cards #20, #30, #2310`, where 2310 is a task. The rule "no card has it: the task" is needed.

### Who draws it

| Surface | How |
|---|---|
| Backlog description (Mac node, `backlog.get.descriptionHtml`), wiki page, docs popup, `docs.read` | `docrender.Render`; a card is `<span data-card="fc_…" title="…">#47</span>`, a task stays `<a href="clubmate-doc:/task/47">` |
| Card text, Accept when, posts | the `markdown` node gets the optional props `taskLinks` and `cardLinks`, same shape as on `message` (`internal/sdui/catalog.go`, `cardLinksCheck` exists) |
| Short posts (280 characters or less, drawn as a row) | with a linked number they go the way of a long post. 3 of 42 have one, so no new field of a row |
| Transcript | as now; only the word rule comes from docrender |

`descriptionRev` hashes only the raw text. It must include the drawn HTML, or a changed link never reaches the web view. The wiki `Rev` already hashes the HTML.

`document.js`, in `setBody` before `replaceChildren`: each `span[data-card]` becomes `<a href="clubmate-doc:/card/ID">` with the same class, title and children. Goldmark drops raw HTML, so a page cannot forge the mark. An `<a>` without `href` is no option: `document.css` colours every `a`.

### Who opens it

| Handler | Change |
|---|---|
| docs `openDoc` (popup.go) | `/card/`: close the popup, then `factory.reveal` |
| wiki `openLink` | `/card/` before the scope check |
| backlog `refAction` | `/card/` beside `/task/` |
| factory `actionOpenDoc` (screens.go) | `/card/` → `show(cardTarget)`, `/task/` → `backlog.reveal`; in a watched board only `/card/`, before `openPaper` |
| agents `openDocLink` | none |
| phone `Navigation.openLink` | `/card/` pushes `.section(factory, card:ID)` on the present stack, so Back returns to the page; `/task/` pushes `.task` |
| phone `follow` in TaskDetailViews | `/card/` the same way |

Only the user's press opens a card: each handler refuses `ev.Agent` and passes `ev.Caller` on.

### The transcript reads the same source

`cardTitles` (plugins/agents/tasklinks.go) goes away in part A; `numbered` takes the cards from the cache of `cardcall`. The cache keeps three answers apart: read, unknown command (no Factory: no cards, tasks link as now) and failed (`cardsKnown` false). `taskTitles` stays: `factory.refs` has no list of tasks. An event does not draw old entries again, as now.
`factory.cards {slim}` stays: it is a visible command.

### A number belongs to the reader's workspace

The wiki is shared, a card number is not. "card #47" in a page that was written in workspace A opens card 47 of workspace B for a reader in B, and a test card in the dev app. An attachment is exact, a number in text is not. Accepted under default 7; it goes into `docs/wiki.md` and into the notes for the picture gate.

## 2. Attachments

### Data

Key `pin/<workspace>/<card>/<kind>/<ref>`, value:

```go
type pin struct {
	Workspace, Card string
	Number          int
	Title           string
	Kind            string // wiki, task, card
	Ref             string // "<project>/<page>", "12", "fc_…"
	Place           string // title of the place when attached
	By              Address
	At              time.Time
	Off             *time.Time // the user detached it
}
```

- Card to card is stored once: `Card` is the smaller id. Both pages read the same key.
- A part of a card stands for its parent card.
- `Number` and `Title` are for a card that this Mac lost (a board that was forgotten or moved away). The live values win.
- `Off` stays after a detach by the user, so that the card's own session does not attach it again. An explicit attach (user, or `cards` of `wiki_write`) clears it.
- All keys load at start. Order of a change: storage, memory, event. A crash before the event is harmless: readers pull at `factory.ready`.
- An older build ignores the keys and leaves them.

### Commands (hidden, not agent tools; new ids in `pkg/cmdid`)

| Command | Who | What |
|---|---|---|
| `factory.refs {}` | plugins | `{cards: [CardRef], wiki: {"<project>/<page>": [CardRef]}, tasks: {"12": [CardRef]}}`. `wiki` holds the links of all workspaces |
| `factory.attach {cards, place, auto?}` | the user (Mac, phone); the Wiki plugin for an agent, kind `wiki` only | idempotent; `{attached, skipped: [{card, why}]}`. `auto` obeys `Off` |
| `factory.detach {card, place}` | the user only | sets `Off` |
| `wiki.reveal {page}` | the user only | opens the page on the Mac, as `backlog.reveal` does |

`factory.attach` and `factory.detach` are `remote`: the native task page uses them.

`CardRef {id, number, title, state, tone, ended, note, opens}` and the client (`Fetch`, `Resolve("#47")`, and a cache that reads again on the event, one read at a time) go to `plugins/internal/factoryapi`, beside the types that are there. (Built: `factoryapi` holds only the types and topics. The cache, the read on the event, the row, the press and the reveal are in `plugins/internal/cardcall`, because an api package holds no behaviour. The user said yes to this package on 24 Dec 2026.) Precedent: `agentcall`.

### State words (`rules_refs.go`, pure)

`In progress` · `Done · 23 Dec` (with the year when it is not this year) · `Reverted` · `Won't do` or the present words of `endStates` · `Draft`.
The date: `Ended.At` for a card that ended without Done; for Done `Landing.At`; when that is zero (a card moved to Done by hand: 2 of 46 today) the time of the last item of `store.log(ws, card)`. This is the step log that is stored in the card value and is in memory, not the thread. When the log is empty too (card #14), the word is `Done` with no date. `Card.Since` is the time of creation, so it is no option.
"Reverted" is mine: after half a year a reader must not trust a card whose code went away. New field `Landing.RevertedAt`, set in `revertLanded` (landing.go) before the check for the mark, and in `revertRead` (prwatch.go) when the revert PR merged. `Landing.Reverted` is no source: it is set when the revert starts. A new landing makes a new `Landing`, so the field goes away with it. No card is reverted today, so nothing is filled in afterwards.
`note` when the card does not open: `In the workspace ‹name›`, `Its board is not on this Mac`. Then `opens` is false and the row is text.
A card of another workspace: the snapshot takes its live state only from memory and never calls `store.ensure` for it. The loop loads all workspaces with a board at the start (`loadKnown`, pull.go), so the state is normally there. Not loaded: stored number and title, the note, no state word.

### Event

`store.touched` marks the workspace. 200 ms later Factory builds the snapshot, compares its hash with the last one and publishes `factory.refs.changed {workspace}` only when it differs. A card that moves between steps stays `In progress`, so the usual work of a board sends nothing.

Wiki, for any workspace: read again, draw the present workspaces. Backlog: read again, draw, and publish `backlog.changed {id, kind: "cards"}` for the tasks whose cards changed; the new phone reads the open task again on it. Render paths read only the cache.

### Wiki

- A section `Cards` in `margin()` and in the folded line. Newest first, 5 rows, the rest in a `<details>`. Rows use `data-card` too.
- A header button `Cards · N` with a popover: the list, and Detach in the row's menu. The column is plain HTML and cannot send an action, and `.html` and `.mmd` pages have no column at all. The Designer decides the look.
- `wiki.read` gets `cards: [{id, number, title, state}]`, the newest 20, and `cardsTotal` when there are more.
- `wiki.write` gets `cards: [string]` ("#47" or an id). Order: resolve all against a fresh snapshot (an unknown one, or a full page: refuse, nothing written) → write the page → attach. When the attach fails, the reply has `note`; it is no error, since the page is written.
- **Own card.** After each `wiki.write` by a session: the new field `workCard` of its row in `agents.sessions` gives the card, `auto: true`. Agents fills it with `cardOf` (cardguard.go), so there is one walk over the parents, and it does not depend on which rows the reply holds. `Session.card` keeps its meaning (the session's own step). `who()` reads the sessions already. Not for pages under `.agents/`, not for reports.
- `Store` does not change.

### Backlog

- **The card made from the task** is in the same block, first, with no Detach. Its source is `Card.Backlog` in the snapshot (`CardRef.own`), not `Task.Board`: `settle` clears `Task.Board` when the card ends, and the row must stay then. It stores no pin; an attach of the same card is `skipped`. A task that was sent twice has two such rows. The button "Open card" stays as it is while the card runs.
- Mac: a block `Cards` beside Links and Attachments; Detach in the menu. `backlog.get` gets the optional `cards`. No new attachment kind: store phones call an unknown one "worktree".
- Phone, native page: a section `Cards`; a tap opens the card, the menu removes it.

### Card page

- A block near Documents (#54): one row for each place, kind icon, title, Detach in the menu. Nothing attached: no block.
- Attach: a form with a search over `wiki.names` (without `.agents/`), `backlog.names` and own cards. `prepare` reads the names before the form is drawn, 2 s limit each; one that fails leaves its kind out and says so. `Copy link` is a button with `copy: "card #47"`.
- **Titles of the places** come from a cache in Factory, per workspace and kind: `{titles, readAt, ok}`. `prepare` of a card page fills it when the card has a pin of that kind: `wiki.names` and `backlog.names`, 2 s each, outside every lock, one read at a time for a workspace and kind (`coalesce.Keyed`). It does not hold back the page: the first draw has `pin.Place`, and the page is drawn again when the read brought another title or a place that is gone. A failed read changes nothing in the cache.
- Factory subscribes to `wiki.changed`, `backlog.changed` and both `ready` events. An event starts a read only when a card page is open that has this page or task among its places. The workspace in `wiki.changed` is not compared: two workspaces can share a wiki.
- `wiki.changed` does not come for a file removed by hand while nobody looks at the Wiki screen (`pollOnce`). So the press is the second guard: when `wiki.reveal` or `backlog.reveal` fails, Factory reads the names again and says "deleted" when the place is not among them (`isGone`). The phone opens the row by `wiki.locate`; for a page that is gone it shows Page Not Found, and the command publishes `wiki.changed`, so the row changes too.
- A place that is gone: `Page deleted` or `Task deleted`, not pressable, can be detached. Only a list that was READ and lacks the place says so. When it could not be read, or came back with no page at all, the stored title shows. Nothing but `factory.detach` ever marks a pin `Off`, and nothing removes a pin: not `wiki.delete`, not a file removed by hand, not a deleted task. A page that is written again at the same path has its cards and its `Off` marks. An unreadable wiki folder also reads as empty.
- Press on the Mac: `wiki.reveal`, `backlog.reveal`, or the card. On the phone each row has the `activity` that `names` gives (`wiki:page/…`, `backlog:task/12`), and a new phone opens it by itself. A store phone sends the press to Factory, which answers with an error in words: "Open task #12 in the Backlog tab". The phone shows it as an alert.
- A watched team board: no block, no Attach.

### Team boards

Attaching writes no thread entry and does not change the `Card`, so nothing of it is in a wire record (`publish.go` needs no filter). `cards` of the snapshot has only this Mac's own cards, so a watcher's wiki never links a number of the watched board, and the watched board never links a number of theirs.

### Prompt

One line in `stepPrompt`, only for the last code step, also for each part of a card (code round 1: the parent has no code step of its own, so nobody else would get the line): "If a page of the wiki explains what you change (wiki_search), update it with wiki_write. Do not add a page for the card."

## Changes to the defaults of the card

| Default | Now | Reason |
|---|---|---|
| 2: title and reason also for a card of another BUILD | the other build does not show the link | the store of a build is its own; the way to show it is the shared `.pages.json`, which an older build wipes |
| 5: a bare #N in a task is the task | unless the same text says "card #N" | 40 tasks; about 10 of the 12 read mean the card |
| 8: 20 cards on each place | wiki page 200; task and card 20 | 55 cards so far, the first landed on 21 Dec (3 days), and decision 11 attaches by itself: a page on a busy subject can be full in days or weeks, and then the newest cards are the ones missing |
| 10: only the user detaches | also: a detach by the user holds against the automatic attach | else the next write of the same session brings it back |

## Two parts, one after the other

- **A. Link in text** (about 600 lines): `pkg/docrender/numbers.go`, `render.go`; `plugins/agents/tasklinks.go`; `factoryapi` (types, client); `factory.refs` with `cards`, the event; backlog `view.go`, `ui.go`, `commands.go`; wiki `ui.go`; docs `scope.go`, `popup.go`; factory `view_card.go`, `screens.go`; `internal/sdui/catalog.go`; `document.js`; Mac `ContentViews.swift`; phone `Content.swift`, `Navigation.swift`, `TaskDetailViews.swift`; docs.
- **B. Attachments** (about 1100 lines): factory `attach.go`, `rules_refs.go`, `view_attach.go`; wiki `commands.go`, `margin.go`, `view.go`; backlog `view.go`, `commands.go`; phone `Backlog.swift`, `TaskDetailViews.swift`, activity rows; `step.go`; docs.

A alone repairs the wrong link in 217 open tasks. The card stays whole: B needs the snapshot of A.

## Checks that must be done, not assumed

1. Old build → new → old with pins in the store: the pins are still there.
2. `kill -9` between the storage write and the event: after the start both sides agree.
3. The four store commits: a `markdown` node with the new props, a document with `data-card` and `backlog.get` with `cards` decode; the number shows as text. Add them to the `make store-contract` fixtures.
4. Factory stopped while a task says "card #47": text, not task 47. After it starts, the card.
5. Rewrite, hand edit and restore of a page with cards: the cards stay, `.pages.json` and `git log` have only the page's own change.
6. A watched board whose number is also a card and a task here: neither opens.
7. Links in a `ClampedText` on the Mac: the present view is a SwiftUI `Text`; the press must reach `openDoc`.
8. The wiki page as tall and as narrow as the iPhone: the folded line has the cards.

Tests that stay: the table of `Pick`, the table of state words, one test of pins (attach, detach, automatic attach after a detach, restart), one store contract row.
