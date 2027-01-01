# Needs you · first round

## Ruling, 30 Dec 2026

The boards show the first round. The user picked, and the build follows this, not the boards, where they differ:

- The action is rare, so it is small and quiet: a dim bell on the Mac row under the pointer or the keyboard cursor, and "No Reply Needed" in the menus. There is no green pill and no bar above the composer.
- Changed on 1 Jan 2027: the bell on the Mac row is gone. The user finds the right-click menu enough, and the bell blinked under the pointer.
- On the iPhone and the iPad it is a swipe on the row, and an entry in the ••• menu of the session.
- The last sentence of an unopened result is in.
- In place of the Undo of five seconds, "Put Back in Needs You" stays in the same menus and the same swipe until the next turn.

One press clears a mistaken reminder. Nothing goes to the agent. This round is for approval before any change to the app.

Run `node design/work/needs-you-dismiss/boards.mjs` from the root of the checkout. The command writes self-contained pages under `build/design/needs-you-dismiss/`. Present `round-1.html` for the whole round. Use `action.html` and `preview.html` for the two independent decisions. The four detail pages are `mac.html`, `iphone.html`, `ipad.html` and `document.html`. The theme switch works without scripts.

## Reference

- The list and session tables for Companion come from the two passports in this checkout. The Mac, Inbox and ask document tables in `inventory.json` cover the elements of the corresponding passports in `design/screens/` at `16d1d2661`. Their wording follows this checkout where the code differs.
- On the Mac, `macDraw.needs` and `macFolds.own` put the session in one group at a time. On Companion, `AgentsTree.swift` also keeps the worktree row. See `setListRows`, `rowWordsOf` and `SessionRows.swift` for the ordinary finished state. It has no last sentence.
- The Mac header and field follow `plugins/agents/view.go`. On Companion, `SessionScreen.swift` and `QuestionViews.swift` put a question that occupies its own final paragraph above the composer. That paragraph returns to the message when the reminder goes away.
- The registry references were Agents-1280, P-Land-Review, Pad-Agents, P-Ask-Doc-Card and C-Inbox. The frames show the relevant parts of each screen. On a narrow review page, the two iPad panes stack for reading.
- The five-second Undo follows the timing of the answer bar for a document. The new action has no key binding. All existing keys keep their meaning.
