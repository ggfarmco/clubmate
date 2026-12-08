# Ask doc round 5 · UI check against the boards (5 Dec 2026)

Branch `feat/askdoc-send-flow` at `c084faf60`. Shots: `ui-check/`.

## Method

- Companion: fixtures (`AskDocFixture.swift`) on own simulators, iPhone 18 Pro (dark and light) and iPad Pro 11" (dark, landscape), driven by a temporary XCUITest (removed after the run). Shots: `ui-check/iphone-dark/`, `iphone-light/`, `ipad/`. Held shots read "29x s" because the fixture holds 300 s.
- Mac: `make app`, `scripts/test-app.sh` (a copy in `build/uicheck/` that also forwards `CLUBMATE_ASKDOC_HOLD_MS`; hold 90 s), fake agent, Mate dark, 1280×800 and 900×800.
- **The Mac flow does not work as committed** (B1, B2). All Mac shots after B1 was seen (`mac-10` and later, except `mac-09-held-unpatched`) use a temporary agents plugin built with `go build -overlay` (`build/uicheck/overlay/`): a `~rec` suffix on the record's action ids, and no `tone` on the toast stack. No tracked file changed.

## Mac · blockers

| # | screen | board | difference | real/cosmetic | likely file |
|---|---|---|---|---|---|
| B1 | after Send (held) and after Not this approach (rejected) | Mac-Send 1, Mac-Reject 2 | The session view tree is refused: `invalid sdui tree: stack[2].card[0].stack[2].button: duplicate id "ask:…/ask-1/op/reopen"` (held: the same for `…/op/undo`). The record and the bar give their button the same id. The Mac stays on the doc page and the new session state is not drawn. | real, blocker | `plugins/agents/askdoc_page.go` (`askRecordNode`, `askDockNode`, `askOpNode`) |
| B2 | after Undo | Mac-Send 3 | The doc page tree is refused: `invalid sdui tree: stack[0].stack[3].stack: unknown prop tone`. The doc does not open while the toast lives. | real, blocker | `plugins/agents/askdoc_page.go:127` (`sdui.WithTone(sdui.HStack(…))`) |

`make test` has no failure that points at B1 or B2, so no test catches them.

## Mac · differences

| # | screen | board | difference | real/cosmetic | likely file |
|---|---|---|---|---|---|
| M1 | held bar | Mac-Send 1 | ⌘Z does not undo, also with no text field focused: Edit › Undo claims the key, so the button shortcut never fires (`KeyCombo.fires` returns false for a menu key). The bar still prints `⌘Z`. | real | `client/Clubmate/SDUI/InputViews.swift` (`fires(on:)`, `ButtonPress.handle` with `yieldsToText`) |
| M2 | typing during the hold, after Queue | Mac-Send 2 | A row "Queued, not sent · **Send queued**" shows under the bar. Send queued does nothing during the hold. | real | `plugins/agents/view.go` (`queueView`) |
| M3 | sidebar row, held | Mac-Send 1, 2 | No "sending 4 s" on the row. `askHoldWord` reaches only the tooltip (`activity`). | real | `plugins/agents/sidebar.go` (`rowWordsOf`) |
| M4 | sidebar row, rejected | Mac-Reject 2, Parts | Row reads "↑ asks", not "write why". | real | `plugins/agents/sidebar.go` (`rowWordsOf`) |
| M5 | session header, held / rejected | Mac-Send 1, Mac-Reject 2 | Held: done check glyph and no badge; board: running glyph and badge "sending". Rejected: badge "waiting for you"; board: "write why". | real | `plugins/agents/view.go` (header badges) |
| M6 | reason sent | Mac-Reject 3 | The user bubble shows the whole `[Clubmate] The user rejected your ask doc … Their reason follows.` text. Board: the record, then the message as typed. | real | `plugins/agents/askdoc_hold.go` (`askIntercept`, `askTakeRejectLocked`: the prompt text replaces the echo) |
| M7 | change copy, Cancel / ⎋ | Mac-Record 2 ("⎋ cancel") | The plugin cancels the copy, but the page does not go back. It still reads "changing" until another render, then stays as a read-only "cancelled" doc with a lock. | real | `plugins/agents/askdoc.go` (`askAct`: only send and reject navigate) |
| M8 | change copy footer, Claude mid-turn | Mac-Record 2 | Footer reads "1 change · 2 comments". Missing: "Claude already has your first answers" and "Claude is mid-turn: sends after it". | real | `plugins/agents/askdoc_view.go` (footer) |
| M9 | held bar of a change copy | Mac-Record, contract § 1 | Line reads "5 answers · 2 comments · 1 note" and title "Sending your answers", but only 1 change goes. The record under it says "1 change". | real | `plugins/agents/askdoc_card.go` (`askDockOf`, `askSentParts`) |
| M10 | after Undo, toast | Mac-Send 3 | Toast sits in the top crumb bar, right side. Board: a floating toast at the bottom centre, above the footer. | real (placement) | `plugins/agents/askdoc_page.go` (`askPage`) |
| M11 | composer, rejected | Mac-Reject 2 | No caption "Sends with a line that you rejected the doc · × on the chip reopens it". The contract's `askComposer` has no caption for rejected. | real (missing words) | `plugins/agents/askdoc_card.go` |
| c1 | dock, rejected | Mac-Reject 2 | "Doc closed · Claude waits for your reason"; board adds "· nothing sent yet". Matches the contract. | cosmetic | `askdoc_card.go` |
| c2 | record, rejected | Mac-Reject 2 | Record has Reopen doc and Open the doc; board record has no button. Follows the contract. | cosmetic | — |
| c3 | held composer, empty | Mac-Send 1 | "Queue" and the caption show before any text; board shows them only while typing. Follows the contract. | cosmetic | `askdoc_card.go` |
| c4 | sent bar | Mac-Send 4 | "Next waiting: …" is a ghost button; board: a filled accent button with "→". | cosmetic | `askdoc_page.go` (`askDockNode`) |
| c5 | held record head | Mac-Send 1 | No leading status glyph. | cosmetic | `askdoc_page.go` (`askRecordNode`) |
| c6 | Changed answers record | Mac-Record 3 | Old value is muted, not struck; no space after "→". | cosmetic | `askdoc_page.go` (`askRecordNode`, `row.Was`) |
| c7 | change copy banner | Mac-Record 2 | Banner is wider and starts left of the doc column. Words follow the ruling ("only changes are sent"), not the board's longer line. | cosmetic | `ClubmateDocument/Web/ask.css` |
| c8 | status bar | all Mac boards | No per-state key hints ("⌘Z undo · ⌥N next waiting"). | cosmetic | — |
| c9 | ··· menu | Mac-Reject 1 | No "Copy link" row. Not new in round 5 (never built). | cosmetic | — |

## Mac · matches

- Doc header: "Not this approach… ⌥X" ghost button, compact (icon + ⌥X) at 900; ··· first row, separator, Skip the rest; no Dismiss.
- ⌥X on the page; (patched) back to the session with the composer focused.
- (patched) Rejected record words, "Doc closed" bar with Reopen doc, chip "Why not this approach · goes to Claude" with ✕, "Send to Claude"; reason-sent record words.
- (patched) Held record "Sending in n s… · …" with Undo and the answer rows; bar with ring, "Sending your answers in n s", counts, "Next waiting → ⌥N" (⌥N works), Undo, Send now; caption "Queued after your answers · Undo keeps it here, unsent".
- (patched) Undo button: doc back with every answer, comment and note; the queued text returns to the composer unsent.
- (patched) "Sent · Claude has your answers" bar with Next waiting and ✕; Answered record with Change answers.
- Change copy: badge "changing", banner, "changed · was 0.9.4, 0.8 LTS", "1 change", "Cancel ⎋", "Send changes ⌘↩"; "Changed answers · … · 1 change · sent after the first answers" record and "changed HH:MM" on the first.

## Companion · blockers

| # | screen | board | difference | real/cosmetic | likely file |
|---|---|---|---|---|---|
| P1 | iPhone, after Not this approach | iPhone 2 | The keyboard covers the "Doc closed" bar, the chip and the composer: composer at y=777, keyboard from y=590. The user types blind. A cold open of a rejected session (no keyboard) is right, and the iPad is right. Shots `iphone-dark/…-19`, `…-20`, `…-04`. | real, blocker | `Companion/Plugins/Agents/SessionDetailView.swift` (`store.askFocus`, line ~159; dock inset with the keyboard) |
| P2 | iPhone and iPad, record "Change answers" | iPhone 4 → 5 | The tap does not open the editable copy. The session stays and only gets the "Changing your answers" card and bar. Shot `…-21`. | real, blocker | `SessionDetailView.swift` (`askAct` "change"); probable cause, not proved: `AgentsStore.askEvent` → `loadTranscript` returns at once when a load is in flight, so `askDocWaiting` finds no copy |
| P3 | iPhone and iPad, change copy | iPhone 5 | No Cancel: not in the answer bar, not in ···; the web footer is native on the phone. `state.change` is not decoded. | real, blocker | `CompanionKit/AskDoc.swift`, `AskDocViews.swift` (`AskAnswerBar`) |

## Companion · differences

| # | screen | board | difference | real/cosmetic | likely file |
|---|---|---|---|---|---|
| P4 | change copy bar | iPhone 5 | No "Sends after Claude's turn" (same gap as M8). | real | `askdoc_view.go`, `AskDocViews.swift` |
| P5 | held record | iPhone 3, iPad 2 | Head is only "Sending in n s…". The doc name and counts ("PR #212 · 5 of 5 · 3 comments · 2 notes") are gone; the Mac shows them. `headline(now:)` replaces `head` with `holdLine`. | real | `CompanionKit/AskDoc.swift` (`Record.headline`) or the plugin's `holdLine` |
| P6 | held bar | iPhone 3, iPad 2 | No second line "5 answers". The plugin sends `askDock.line`; `AskDock` does not decode it. | real | `CompanionKit/AskDoc.swift` (`AskDock`), `AskDocViews.swift` |
| P7 | sent bar | iPhone 4 | "Sent / Claude has your answers" and "Next →": the next session is not named. Board: "Next: Rate-limit notices". | real | `AskDocViews.swift` (`AskDockView.lines`) |
| P8 | rejected record (iPhone) | iPhone 2 | Head is cut: "Not this approach · PR #212 · waiting for your reason · not…". Board: title, then the full line under it. | real | `AskDocViews.swift` (`AskDocRecordView`, `.lineLimit(2)`) |
| P9 | session header, held / rejected | iPhone 2, 3, iPad 2 | "Waiting for you". Board: "Sending in 4 s" / "Write why". `headerState` has no ask word. | real | `plugins/agents` (field), `SessionDetailView.subtitle` |
| P10 | iPad held bar, ⌘Z | iPad 2 | ⌘Z does nothing (⌥N works in the same launch; simulator only), and Undo prints no ⌘Z. | real | `AskDocViews.swift` (`actionButton` "undo") |
| P11 | ··· on the doc | iPhone 1, README ruling 1 | "Asides · 2" is above "Not this approach…"; the ruling says first row. | real (order) | `AskDocViews.swift` (page toolbar menu) |
| c10 | ··· row | iPhone 1 | No ⊗ icon, no "Copy link" (never built). | cosmetic | `AskDocViews.swift` |
| c11 | rejected composer | iPhone 2 | Chip is a row above the field, not inside it. | cosmetic | `SessionDetailView.swift` |
| c12 | records | iPhone 2–4 | Record keeps the R4 layout (headers, notes, comments, "Open the doc"; one-line head), rejected has Reopen doc (contract); held icon is a paper plane. | cosmetic | `AskDocViews.swift` |
| c13 | iPad held bar | iPad 2 | Has "Next waiting →" (contract and Mac); the iPad board omits it. | cosmetic | — |

## Companion · matches

- iPad capsule "Not this approach… ⌥X" left of search and ···; ⌥X rejects; no Dismiss.
- Reject pops to the session with "Doc closed · Claude waits for your reason", Reopen doc and the chip with ✕.
- Held: pops to the session; ring, Undo, Send now; Queue caption "Queued after your answers · Undo keeps it here, unsent".
- Undo: doc back, toast "Send undone · nothing went to Claude", the queued text back in the composer.
- Sent with nothing waiting: no Next, ✕. ⌥N on the iPad opens the next session.
- Change copy: badge "changing", banner, "1 change", "Send changes".
- List rows "sending n s" and "write why".

## Fixture gaps (not product findings)

`AskDocFixture.swift` differs from the plugin, so these were not judged on the phone: the change copy keeps `reject`, "Skip the rest", "Next" and has no per-question `changed`; held and rejected sessions are `waiting` (so "Queue a message" / "Sends after the current turn" show); the rejected row lead is "Asks:" (plugin: "Not this approach:"); the held `askDock` has no `line`.

## Not checked

Mac light theme; a real device; the phone against a real core; "changed · was …" on the phone (fixture gap).

## Tests

`make test` (5 Dec, loaded machine): one failure, `plugins/agents` `TestOutcomeHandedOffChildLandsInItsArmAndTreeOnce` ("stop the session's running turn before handing it off", `outcomes_test.go:267`). It passes when run alone; not an ask doc test. Nothing committed; no tracked file changed.
