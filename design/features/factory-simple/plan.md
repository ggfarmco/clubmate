# Card #59 "Борда проще": implementation plan

Code read at main c45fa80e9. Target: `build/factory-design/card-59/final.html` (approved, v5) and its frames
`build/factory-design/card-59/r5-consistency/png`. Inventory of today's elements and actions: `r1/inventory.md`.
Cards #55, #56 and #58 are landed: nothing to wait for. No code was built or run in this step.

## Limits

- No new stored field, no new module, no new port. Every line comes from data that the plugin has now.
- Protocol: add only. No node, prop, event or page id is renamed, removed or given a new meaning.
- Old event ids stay handled (`answerPick`, all page keys): phones of builds 1.0-1.3 still send them.
- No comments in code. UI text is English. Colours come from roles.

## Mechanisms (all in part `base`)

### M1. Keys: one list, not printed
Today the page has a printed key line (`withKeyLine`), a `hints` string for ⌘/ and `hint` words on buttons. They are
written apart, and ⌘/ does not follow a rebind.

- `plugins/factory/rules_keys.go` (new file in the same package, pure): `pageAction{Combos []string; Label string; Node string}`
  and `actionsOf(kind, state) []pageAction`. `pageKeys` takes this list and makes the combos of the `keys` node, the
  `hints` string (kept: watched pages and an older client read it) and the new prop `entries: [{keys, label}]`.
- `pkg/sdui`: `WithKeyEntries(node, entries, quiet)`. Props of node `keys`: `entries`, `quiet` (bool).
- `quiet: true` means for all descendants: a button, a menu entry's label and a choice option do not print their key; the
  key goes to the tooltip (Mac) and to the menu entry's key column. Other plugins do not set it, so their screens stay.
- The Mac resolves every shown combo through `ShortcutOverrides.shared` (the function that `KeysNodeView` uses for the
  handler), so ⌘/, menu, tooltip and handler agree after a rebind.
- Removed from Factory: `withKeyLine`, `shortKeyLine`, `keyLine`, `boardKeyLine` function, `macKeyLine`, `watchedKeyLine`,
  `pageKeyLine`, `historyKeyLine`, `keysSuffix`, `HeaderProps.KeysIn` use, `HeaderPick.Keys` use. The words of each
  `*KeyLine` const move to `actionsOf`. SDUI props `keys`, `keysShort`, `keysIn` stay in the catalog.
- The lists live beside their owner: `rules_keys_board.go`, `rules_keys_card.go`, `rules_keys_decision.go`,
  `rules_keys_rooms.go`. `rules_keys.go` holds only the type and the join. So a later part does not edit a shared file.
- The full list of actions with mouse and key is the table in `final.html` (from "Общие команды" to "Формы"). It is the
  acceptance list for `actionsOf`.
- Gaps to fill in the lists: ⇧B on the board; ⇧B ⇧T ⇧W ⇧J on Team, Workflow, Journal; Tab on Workflow; R on Team.
- `viewer_page.go`: `watchedHints` is an exact-text whitelist. Replace it by a filter of `entries` on `watchedKeys`, so a
  watched board shows only what it can do and new words cannot fall out silently.

### M2. New pages
New kinds in `screens.go`; `base` registers all with a stub, the owner part fills its own file:

| kind | page | file | owner |
|---|---|---|---|
| `timeline:<card>` | all posts and moves, `Moves only` | `view_card_timeline.go` | card |
| `text:<card>` | Description: Text, Accept when | `view_card_text.go` | card |
| `steps:<card>` | All steps, time and cost of the card | `view_card_steps.go` | card |
| `spend:<board>` | Journal: Time and cost | `view_board_spend.go` | rooms |

The role page exists (`rolePage`, a query of `team:`). Each kind goes to: `pageOf`, `plainTree`, `act`, `back`,
`isDetail`, `pageExists`, `scope.covers`, `showsClock`, `prepare`, `viewer.go`/`viewer_page.go` (`linkOf`, `watchedKinds`),
the page list of `publishPages`. An existing link with an old id opens as before.

### M3. SDUI additions (`pkg/sdui/node.go`, `internal/sdui/catalog.go`, `docs/sdui-protocol.md`)
- `boardCard`: `ask` (the question), `by` (who asks), `rule` (who decides), `act` (word of the action), `stuck` (reason).
  `title`, `state`, `tone`, `fallback` keep their full text: builds 1.0-1.3 draw only them.
- `boardColumn`: no change; `kind` already gives amber and red.
- `header`: `number` (`#55`) beside `state`. The row of Board, Team, Workflow, Journal is the `tabs` child that the header
  can hold today (`headerTabs` in `SDUIAccessors.swift`); the phone learns to pin it.
- overflow button: `menu {label, detail, checked, group}`. A client that knows it draws icon, tick and dividers. The
  button's own `label` stays a full sentence for older phones, e.g. `Stop cards from automation`.
- `ask` (new node type in `typesAfterStore`): one child, the form with radio choices and Send; needs a `fallback`, which is
  today's phone form (`tapRows`). `ForSlot` puts the `ask` in `newer`. Result:

| | Mac plugin old | Mac plugin new |
|---|---|---|
| phone 1.0-1.3 | tap sends | tap sends (fallback) |
| phone new | tap sends | pick, then Send |

  So no capability has to travel to the plugin. Builds 1.0-1.2 have no `choice` node, which is why a bare form with
  `choice` is not an option. The Mac gets the form directly.

### M4. One text for one request
`needs.go needQuestion` is the only source of a question's words. For a form with one field and no text of its own it
returns `Headline(form.Text, field.Title, 0)`; today a field with empty text is dropped. Tile, sidebar target, Needs you,
card block, decision page and phone take it from there. `needAction` is the only source of `Answer` / `Decide` / `Open`.

## Parts

`base` first; then `mac`, `phone`, `board`, `card`, `rooms` in parallel; `decision` after `card`.

### base (about 1,500 lines)
1. M3 in `pkg/sdui/{node,older}.go`, `internal/sdui/catalog.go`, `internal/sdui/export.go`; decoding in
   `client/ClubmateProtocol/Sources/ClubmateProtocol/{SDUI,SDUIAccessors}.swift`; fixtures in `client/StoreContract/Fixtures`.
2. M1 in the plugin: `rules_keys.go`, `screens.go`, `view_docs.go`, and the mechanical removal in all `view_*.go`.
3. M2 stubs, router and watched lists. New `contributes.shortcuts` texts in `plugins/factory/plugin.json`.
4. M4 in `needs.go`, `needAction` in `view_board.go`.
Proof: Go tests of `pkg/sdui`, `internal/sdui`, `plugins/factory`; `make protocol-test`; `make store-contract`; in the
test-app every Factory page opens, no key line is drawn, ⌘/ lists no fewer actions than `r1/inventory.md`.

### mac (about 1,500 lines)
- `KeysNodeView.swift`, `StatusBar.swift`: ⌘/ from `entries` with overrides; environment value `quietKeys`.
- `InputViews.swift` (`.help` at line 89, `keyLabel`, `keyWord`): in quiet mode no printed key; tooltip `Label  Key` also for
  text buttons; `keyWord` goes through `ShortcutOverrides`.
- `ContentViews.swift` (`HeaderNodeView`, `HeaderMoreMenu`): number and state in the row, tabs in the header, menu with
  icon, tick, detail, dividers, key column.
- `BoardNodeView.swift`: tile order (question, title, footer), action word, selected fill, empty board.
- `ChoiceNodeView.swift`: ⌥1-9 only picks, ⌘↩ sends, Send disabled with no pick or an empty Other.
- `ContainerViews.swift`: right column folds when reading width is under 560 pt.
Proof: frames at 1568 and 1000 pt, light and dark; hover names the key, also after a rebind in Settings › Shortcuts;
focus is always visible; an Agents screen and a Backlog screen look as before.

### phone (about 1,800 lines)
- `BoardNode.swift`: columns side by side with rails and horizontal scroll in place of the list and its pushed screen.
- `PageHeader.swift`, `SectionScreen.swift`: `#55` and state in the bar, title joins after scroll, sections row that hides
  on scroll, menu with ticks and dividers.
- `SDUINodeView.swift`, `ChoiceNode.swift`, new `AskNode.swift`: node `ask`; pick, then Send.
- `DecisionFoot.swift`, `DecisionNode.swift`, `ChatPanel.swift`: action bar replaces the tab bar on an answer page; buttons wrap to
  two rows at +4 on 300 pt; the thread field floats over the tab bar.
- iPad: two columns; key caps hidden in quiet mode, ⌘-hold list from `entries`.
- `FactoryFixture.swift` and Companion tests that name `sdui.board.column.*`.
Proof: iPhone and iPad simulator, light and dark, font +4; last row reachable above the bars; build 1.3 fixture passes.

### board (about 1,100 lines)
- `view_board.go`: `homeTree` (Filter, New card, Needs you N, Stuck N, Daily retro, Boards), no `needRows`/`blockedRows` per card,
  `phoneItems`; `boardView` header without `teamLine` and automation row, new menu; `boardNode` without `stepGroups` in In progress;
  `boardCard` with the M3 fields; empty board.
- `rules_tile.go`: `stepLine`, `tileExtra`, `placeOf` (15 steps, Done is not a step).
- `view_needs.go`: list + preview with one button, Stuck below, answered rows pale, Tab kept; phone opens the target.
- `view_idea.go`: New card as a dialog; ⌘N, Esc and saved draft stay.
Proof: each wait is named once in the tile; board with 0 cards, 1 card, 30 cards, a long title; watched board.

### card (about 2,400 lines)
- `view_card.go`: `cardView`, `cardHeader`, `sideColumn`, `threadView`, `cardForm`, `cardAct`, `cardKey`. P and F get a mouse way.
- `question.go`: `questionView.node/fields/buttons`: radio + Send on both clients, `ask` with `tapRows` as fallback on the phone;
  drop `actionAnswerPick` from the new form, keep its handler and the stale check (`asked`, `rowPrefix`).
- `view_cardline.go`, `rules_cardline.go`, `view_cardwait.go`, `view_closing.go`: the "now", stuck and done blocks. A stuck reason
  offers only the actions that it has today.
- `view_documents.go`, `view_decided.go`, `view_parts.go`, `view_events.go` (sent back without warning tone), `view_times.go`, `view_spend.go`.
- New `view_card_timeline.go`, `view_card_text.go`, `view_card_steps.go`.
- `view_waits.go`, `view_council.go`, `view_opinions.go`, `view_askdoc.go`, `view_pr.go`, `view_attach.go`, `view_cardwait_form.go`: words and layout.
Proof: states working, parts, question with 1 field, several fields, text only, Other, question in Agents, stuck (each
reason), waits for a card, done, closed, discussion, watched card. A question that changes between pick and Send is
refused and the page shows the new one. Same after a plugin restart.

### decision (about 900 lines, after card)
- `view_gate.go`, `view_gate_phone.go`: narrow column, who decides and when, documents to approve first, summary folded by its own
  headings (no headings: full text), foot with the consequence.
- `view_ends.go`, `view_lands.go`: `Merge into`; every warning, hold and condition of `endLines` stays visible above the buttons.
- `view_review.go`: one word `Review changes`; the program that the user chose (#56) stays.
- `view_talk.go`, `view_discuss.go`: Send back, Ask in thread as dialogs; Discuss opens the Agents chat.
Proof: merge gate and ordinary gate, ends with PR and with merge, committee, fallback paused, held commits, sign-in error,
settings changed while the page is open (`seeEnds`), watched gate.

### rooms (about 2,000 lines)
- Team: `view_team.go`, `view_team_roles.go`, `view_team_form.go`, `view_profile.go`, `view_people.go`.
- Workflow: `view_howto.go`, `view_route.go`, `view_merge.go`, `view_branches.go`, `rules_workflow.go`: numbered list + panel of the step.
- Journal: `view_journal.go`, `view_history.go`, new `view_board_spend.go`: one row per card, Filter popover.
- `view_day.go`, `view_day_talk.go`, `view_day_tidy.go`, `view_share.go`, `view_link.go`, New board.
Proof: all four sections of an own and of a watched board; a board with 3 steps and with 15; Journal empty and with a year of
cards; Workflow keys j k ↩ Tab work at once after ⇧W (backlog #2386).

## After the parts (one developer, in the card branch)
1. `docs/shortcuts.md`, `docs/factory.md`, `docs/remote.md`, `docs/sdui-protocol.md`, `design/features/board/rules.md` § Keys,
   `.claude/skills/clubmate-ui/references/design-language.md` (principle 5 and Detail view, text in the consistency post).
2. Copy this plan into the branch. Merge main. Search for dead words (`Lands in`, `All keys`, `KeyLine`).
3. `make app`, Companion on iPhone and iPad, `make store-contract`, `git_test` once. The look runs as its own `ui-check` child.
4. Acceptance: the 9 checks of the Analyst.

## Files that only `base` changes
`pkg/`, `internal/sdui/`, `client/ClubmateProtocol`, `client/StoreContract`, `plugins/factory/plugin.json`, `screens.go`, `needs.go`,
`rules_keys.go`, `viewer.go`, `viewer_page.go`, `viewer_docs.go`, `view_docs.go`, `view_text.go`, `screens_test.go`, `e2e_test.go`.
A later part that needs a change there says so in the thread; it does not edit them on its own.

## Risks
| Risk | Guard |
|---|---|
| An action loses its key or its mouse way | compare `actionsOf` with `r1/inventory.md`, both ways, in `base` and again at the end |
| Store phone loses the question or the state of a tile | `title`/`state` keep full words; fixture of the board and of `ask` for 1.0-1.3 |
| A watched board offers a forbidden action | `entries` filtered by `watchedKeys`; `prune` lists get the new nodes explicitly |
| Quiet mode hides keys on other screens | the environment value is set only below a `keys` node with `quiet` |
| Double answer after pick, then Send | one submit per form; `asked()` check stays on the server side |
| A new page does not redraw | `covers` and `showsClock` get each kind; look at a working card for a minute |
| Plugin parts land before the client parts | additions are optional; an older renderer draws the older fields |
| Disk: 85 GB free, about 10 GB for each part with an app build | `df -h` when `base` starts; ask below 40 GB; delete app builds after each part |

## Not verified
- That builds 1.0-1.3 open a page kind that they do not know. In the code of today a page id is an opaque string
  (`TabNavigation.swift`, `CardEntry.page`; only `gate:` is special in `RootView.swift:466`). `base` opens each new kind
  with the 1.3 code first; if it refuses, the new pages use a query of `card:`.
- Line counts are estimates from the sizes of today's files.
