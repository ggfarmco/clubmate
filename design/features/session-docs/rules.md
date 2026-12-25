# Session docs — rules (Claude Design rounds 1 and 2, 1 Dec 2026)

The user's ask (1 Dec 2026): a button inside the session that shows the session's docs like an inbox. First the docs the agent wants to show (waiting), then the docs it showed before, so that a closed doc is one step away.

Canvas "Clubmate · Session docs" (pages Today, Language, Round 1, Round 2 · final A). Brief and real shots: `design/session-docs-brief/`. No product code exists yet.

**Ruling (the user, 1 Dec 2026).** Round 1 drew three directions: A header menu, B docs page ("Transcript | Docs"), C composer shelf. The user picked **A** and, of the designer's shared rules, accepted only "a card at once"; on select keep today's rule; no dismiss, no limit, no filter; no key opens the list. Round 2 drew the final set of A with that ruling. The user accepted round 2 and the four calls the designer made past the ruling (§ Designer calls). Where round 1 differs, round 2 wins.

Boards (a PNG next to each `.dc.html`; all on one page in `boards.html`, built from `boards.json`):

| Board | Shows |
|---|---|
| `R2-Rules` | Answers (a) empty, (b) quiet, (c) ⌘K; the button and card states; the nine states; the words; mouse, touch and keys; order; fields |
| `R2-Mac-1280` | Mate dark: another session selected (no button), select (the newest doc opens in the popup), the ▤ Docs menu with Waiting 1 and Shown earlier 4 |
| `R2-Mac-640` | Mate light, a 640 pt main pane: quiet menu, an ask doc waiting (amber count), ⌘K with and without session docs |
| `R2-iPhone-dark` | The doc button with a neutral capsule, the sheet, the long press menu, the quiet sheet |
| `R2-iPhone-light` | The session list row ("Wants to show 2 docs" + "▤ 2"), select opens the newest doc on its own page, the empty session |
| `R2-iPad` | iPad 11" landscape: the popover from the detail column's top bar, the quiet state |
| `rounds/R1-*` | Round 1, not chosen: the three directions side by side (`R1-Spec` has the shared rules S1–S10 and the nine answers) |

## Rules

1. **The button.** A fixed "▤ Docs" button in the session header, before ⓘ (in place of today's chip "▤ ‹shown doc› +N ⌄"). It shows the count of waiting docs. In a 640 pt pane: the icon and the count, no label. iPhone: a doc button in the top bar, before •••; iPad: the same in the detail column's top bar. ⓘ and the transcript-list toggle stay.
2. **Empty.** The button is hidden until the session's first doc. Then it stays until the session closes (docs never leave the list), so ⓘ moves only once.
3. **Badge.** The count is neutral. It is amber when one of the waiting docs is an ask doc (the agent is blocked). No count when nothing waits.
4. **Quiet** (nothing waits, Shown earlier has docs): "▤ Docs" in muted ink with a ghost fill, no count; 640: the muted icon; phone and iPad: the doc button with no capsule. The session row has no doc word.
5. **The list.** Mac: a menu (about 404–452 px wide) under the button; iPhone: a sheet at half height, pull up for full; iPad: a popover. Head "Docs · this session". Two groups with a count each, "Waiting" and "Shown earlier"; a group with no rows is left out. Two-line rows: kind glyph, title, time; then kind · path or state · turn.
6. **Order.** Waiting: newest first, by when it arrived. Shown earlier: newest first, by when it was last shown; opening a shown doc again moves it to the top as "opened HH:MM". Presented docs (`docs_present`) and ask docs sit in Shown earlier like any other. No limit and no filter; the list scrolls.
7. **Title.** The doc's first heading, else its file name. A folder hint ("rules.md · ask-doc/") follows the title when the title is a file name or two docs of the session share a title.
8. **A card at once.** Every `docs_open` leaves a doc card under the reply that called it at once. A waiting card has a dashed edge and ends in "waiting"; it turns solid once the doc opens. A click on a card opens the doc, as today, and takes it out of Waiting.
9. **On select (today's rule kept).** Selecting the session opens the newest waiting doc at once: the popup on the Mac, its own page on the iPhone and iPad (as a card tap does), an ask doc as its page. The other waiting docs stay in the menu and the button counts them.
10. **Leaving Waiting.** Only by opening: from the menu, from its card, from ⇧⌘D Open Doc…, on select, or when the same file and content opens for another session of the workspace (today's rule). No dismiss, no swipe. Closing the session drops the list.
11. **A click on a row** opens the doc (popup; an ask doc as its page) and closes the menu. **⌥-click** on a row: Show in transcript (the menu closes, the transcript scrolls to the doc's card and rings it green for a second). iPhone and iPad: a tap opens the doc on its own page and closes the sheet or popover; a long press opens a menu with Open and Show in transcript.
12. **Keys.** No key opens the list. Inside the open menu: j k move, ↩ opens, ⎋ closes; the first row is focused (newest waiting, else newest shown). ⌘K lists "Session docs…" in its "This session" group with a hint "1 waiting" or "5 docs" (amber when an ask doc waits); ↩ opens the menu at the button with the first row focused. A session with no docs does not list it, so "docs" in ⌘K finds Open Doc… ⇧⌘D.
13. **docs_open while the session is selected** opens at once (today); the card is solid and the doc goes to the top of Shown earlier.

## Designer calls (accepted by the user)

- **Ask doc row.** When an ask doc waits, the Mac row shows the ask doc's own amber word ("5 questions") in place of "▤ N", and the phone capsule turns amber.
- **Phone opens on select.** On the iPhone and iPad, opening a session opens the newest waiting doc on its own page, as the Mac popup does (rule 9).
- **Card kind word.** The card uses the menu's kind word: "Markdown · gates/rules.md · waiting". Today's "Document" goes.
- **Ask doc not sent.** An ask doc that was opened but not sent sits in Shown earlier as "ask doc · open, 3 of 5 answered"; its own card and bar keep the amber.

## States

| # | State | Mac button · Mac row | iPhone / iPad top bar · list line | What happens |
|---|---|---|---|---|
| 1 | Empty: no doc yet | no button · no word | no doc button · usual line | ⌘K does not list Session docs… |
| 2 | Waiting, session not selected | — · "▤ 2" | — · "Wants to show 2 docs" + "▤ 2"; one doc: "Wants to show Land review" + "▤ 1" | The card is in the transcript already, dashed, "waiting" |
| 3 | Select the session | "▤ Docs 1" · "▤ 1" | the doc's page; back shows "1" on the button | The newest waiting doc opens (rule 9); the others stay waiting |
| 4 | Waiting, in the session | "▤ Docs N", neutral | doc button with a neutral "N" | Click or tap opens the list |
| 5 | An ask doc waits | amber count · the ask doc's amber word ("5 questions") | amber capsule · "Asks: 5 questions · ‹title›" | The tone is per session |
| 6 | `docs_open` while selected | no change | same | Opens at once; solid card; top of Shown earlier |
| 7 | Quiet | "▤ Docs" muted · no word | doc button, no capsule · usual line | The list shows Shown earlier only |
| 8 | Leaves Waiting | count −1 | capsule −1 | Only by opening (rule 10) |
| 9 | Session closes | button and list gone | same | The list is dropped |

## Words the plugin sends

| Where | Words | Note |
|---|---|---|
| Button | "Docs" with the ▤ icon; count "2" | 640: icon + count. Accessible name "Docs, 1 waiting" / "Docs" |
| Tone | neutral · warning | warning when a waiting doc is an ask doc |
| Mac row word | "▤ 2" | none when nothing waits; an ask doc's word wins |
| Phone / iPad line | "Wants to show Land review" · "Wants to show 2 docs" | with a capsule "▤ 2", neutral or amber |
| List head | "Docs" · "this session" | iPhone sheet title "Docs" |
| Group headers | "Waiting" · "Shown earlier" + count | an empty group is left out |
| Row meta, Waiting | "Markdown · gates/rules.md · turn 6" + "10:21" | time = when it arrived |
| Row meta, Shown earlier | "Markdown · opened 10:31 · turn 7" · "HTML page · presented · turn 5" · "ask doc · sent, 3 of 5 answered · turn 4" · "ask doc · open, 3 of 5 answered" | time = when last shown |
| Kinds | Markdown · diagram · HTML page · ask doc | the card uses the same word |
| Card | "Markdown · gates/rules.md · waiting" (dashed) · "Markdown · gates/rules.md" (solid) | under the reply that opened or presented it |
| ⌘K | "Session docs…", hint "1 waiting" / "5 docs" | listed only when the session has docs |

## Fields (from `R2-Rules`)

| Field | Shape |
|---|---|
| `docs.button` | `{visible, label, count, tone: neutral\|warning, a11y}`; `visible` is false until the first doc |
| `docs.rowWord` | `{text: "▤ 2", tone}` or null (Mac row) |
| `docs.stateLine` · `docs.capsule` | `{text}` · `{count, tone}` (iPhone and iPad list) |
| `docs.waiting[]` · `docs.shown[]` | doc rows in the order of rule 6 |
| doc | `{id, title, folderHint, kind, path, at, shownAt, turn, replyId, state: waiting\|opened\|presented\|sent\|open, meta, card: {dashed, words}}` |
| `docs.palette` | `{listed, hint, tone}` for "Session docs…" |
| From the clients | `open(docId)` · `showInTranscript(docId)`; nothing else |

## Handoff

Changed by card #60 (Dec 2026): on the Mac, Materials took the place of the header chip and of the ▤ Docs button. `laterDocsChip`, `laterDocsNode` and `sdui.HeaderDocs` are gone; the header has `sdui.HeaderMaterials`, and the list is `plugins/agents/rules_materials.go` (`docs/agents.md` § Materials of a session). The column Today below is the state of 1 Dec 2026.

The plugin decides every state and word above and sends them as fields; the Mac, the iPhone and the iPad only draw them, with one behaviour (CLAUDE.md). The Shown earlier list is new plugin state: it must survive a plugin and a core restart (stored with the session record, like `openOnSelect` and `docsLater` today).

| Part | Today | Change |
|---|---|---|
| Header chip | `plugins/agents/view.go` `laterDocsChip` (`sdui.HeaderDocs`, action `openLaterDoc`), `actions.go` `laterDocsNode` | Becomes the ▤ Docs button with the menu of rule 5; `docsLater` folds into Waiting |
| Kept docs | `plugins/agents/docs.go` (`openOnSelect`, `keepUnseen`, `dropKeptDocs`, `docsLater`), `record.go` | Add Shown earlier (opened, presented, ask doc) with `shownAt`, `turn`, `replyId`; no drop on open |
| Row words | `plugins/agents/sidebar.go` `docWord` "▤ doc", `docWaitLine` "▤ wants to show %s"; `agents.sessions` `docsWaiting` | "▤ N" on the Mac; "Wants to show ‹title›" / "Wants to show N docs" + capsule on the phone |
| Doc card | `client/ClubmateProtocol/.../DocCard.swift` kind word "Document"; Mac `DocCardViews.swift`; phone `TranscriptViews.swift` | A card at once for a waiting doc (dashed, "waiting"); the kind words of the table |
| Companion | `client/CompanionKit/.../SessionScreen.swift`, `AgentsModels.swift` | The top-bar doc button, the sheet (iPhone) and popover (iPad), the long press menu; the interim waiting-doc card of fix/phone-waiting-doc-card goes |
| ⌘K | — | "Session docs…" in "This session" |
| Docs | `docs/agents.md` § "A doc opens only on the session you look at", `docs/shortcuts.md` | Rewrite the section; add the in-menu keys (j k ↩ ⎋) and ⌥-click |
