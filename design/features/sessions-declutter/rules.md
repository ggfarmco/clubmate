# Sessions declutter — rules (28 Nov 2026)

Ruling by Claude Design on the canvas "Clubmate · sessions declutter" (https://claude.ai/artifact/5Zbhg7wbX5z5Fs12TkeVm9, page final; chat https://claude.ai/chat/22dec5e1-2480-4ec2-869e-9b1f85ceef2f). The user picked against round 1 and took the final (28 Nov 2026). Brief: `design/sessions-declutter-brief/`.

The user's pain: the Agents sidebar, the header, the composer footer and the status bar carry too much. "Landing into main" reads like a session; the filter chips, the row times, the composer settings, the / @ hint and the status bar key hints are almost never used; a doc that an agent opens in another session throws the user out of context.

Boards (PNG next to each `.dc.html`; all on one page in `boards.html`, config `design/sessions-declutter-brief/final.json`):

| Board | Shows |
|---|---|
| `final-Agents-1280-Mate` | the whole Agents view at 1280 Mate dark: Needs you group, no chips, rows without times, Land gates unfolded in the dock, the read-only ring popover, the composer chip, the short status bar |
| `final-Drawer-640-MateLight` | the same at 640 Mate light, the ⌃⌘S sessions drawer |
| `final-C-Agents` | the Companion Agents list: Needs you first, home row "↑ asks · 1 child", the same groups and counts |
| `final-Rules` | this ruling as a board, with the handoff |
| `rounds/r1-*` | round 1 (the user picked from it): the assembled A picks, the 640 drawer, the phone, the two direction sheets (A/B/C per question) |

## Principle

The tree holds only sessions, and only words you act on. Facts about a session sit behind the context ring; its settings sit in one quiet chip under the composer. The status bar says how to see the keys, not the keys.

## Ruling

1. **Landing queue → the dock, under Land gates (Q1 A).** The "Landing into ‹target›" group leaves the tree. The folded Land gates row reads "1 asking" when a lander asks, else "2 in line" when a queue has branches, else the gate count. Unfolded: one row per gated repo ("clubmate → main · merge train"), under it the queued branches numbered 1, 2… with a branch glyph and a word: `testing` (accent, the head), `ready`, `held`; gates with nothing in line fold into "N more gates · nothing in line". ↩ on a branch opens the session that lands it, else the gate page with that branch selected. The orchestrator stays in its worktree group with the word `landing` (accent); it is not in Needs you. Dock rules do not change (one open at a time, grows upward, 6 rows then scrolls, j past the tree's last row steps into the dock). Phone: Land gates at the end of the list reads "2 in line"; no "Landing into main" group.
2. **No filter anywhere (Q2, the user's own pick).** The chip row All · Needs you · Open · Running goes and nothing replaces it: no funnel, no menu, no `is:` tokens. Search is plain text over titles and branch names; / focuses it, Esc clears it; a match in a folded group or docked row unfolds it. `<` and `>` are freed. The user's reason: the tree already opens with a Needs you group (`today/user-needs-you-group.png`).
   - **Needs you group:** first in the tree, only while N > 0. Flat: one row per session or run that asks, oldest ask first, amber glyph, no chevron, no right-column word. Its count is the one count; the rail dot and the bell show the same N.
   - **The same session at home:** it stays in its worktree group, in place, with its children, with the asks glyph in plain ink and the pointer "↑ asks". Amber once, where you answer. When the ask is answered, the group row goes and the home row is a normal row again.
   - **Selecting:** either row opens the same session; the row you came from is selected, the other gets the soft highlight; j / k walk both.
   - **Status bar "N need you":** removed (a third copy of the group count).
   - **Phone:** the same Needs you section first with the same rows and count; home rows read "↑ asks" in plain ink.
3. **No time on rows (Q3 A).** The right column is empty unless the row needs a look:

   | Word | When | Ink | Needs you |
   |---|---|---|---|
   | (amber glyph only) | a row in the Needs you group | amber | yes, once |
   | `↑ asks` | the home row of a session or run listed in Needs you | plain | no (counted in the group) |
   | `asks you` | a docked row whose answer is inside it (Service) | amber | yes, once |
   | `failed · exit 1` | ended with an error | red | no |
   | `landing` | the session owns branches in a land queue | accent | no |
   | `review` · `reviewing` · `changes` · `approved` | land-gate rounds (AG-Rules) | accent / plain | no |
   | `▤ doc` | an agent wants to show a doc and you are elsewhere | plain | no |
   | `→ Coder` | a run whose node waits (pointer) | plain | no |
   | nothing | idle, running, done, pass, stopped, ended runs | — | no |

   Time moves to the row's hover tooltip ("16:12 · 49 min ago") and to the popover's Activity line. Closed and Older keep their counts. The Mac and the phone draw the same words.
4. **Ring popover: read-only facts (Q4 B, the user's pick).** Lines: Activity (relative · since start), Branch (branch · worktree, or "no worktree"), Landing (only for a landing session: "1/2 → main · testing"), Context (% bar · tokens used / window), Limits (5 h and 7 d share · reset day). Context ⌘I is the only button. The header loses its caption "Claude · ‹branch› · ‹mode›": the composer chip says model and mode, the popover says branch.
5. **Composer footer: one quiet chip (Q5).** `[Claude Auto · Opus 5.5 · High · Merge to main ⌄] · clip · Send`, tertiary ink. The chip opens one menu with three sections: Agent and mode, Model and effort, Finish. It is the same before and after the first message. A part that differs from the workspace default turns amber ("Claude Plan"). Placeholder "Message Claude… · / commands, @ files" only while no message is sent; after that "Message Claude…".
6. **Status bar: only how to see the keys (Q6 A).** The strings "↩ send · ⎋ read · ⌥⌘← tree" and "j/k block · h/l fold · G newest · i type" go. Left: mode word · core · agents · "7 d 79% · Mon" only at 75% and up. Right, reading: Awake · ? keys · ⌘K; typing: Awake · ⌘/ keys · ⌘K; at 640 "⌃⌘S sessions" comes first.
7. **Waiting doc (Q7 A).** A session you are not in never opens a doc (behaviour from another branch). Its row shows `▤ doc` in plain ink (hover: the file name): never amber, never in Needs you, never in the bell. Phone row subtitle "▤ wants to show agents.md". Going to the session opens the doc and clears the mark. Two or more waiting: the first opens, a header chip "agents.md +1" before the ring lists the rest and goes when all are seen.
8. **Keys.** Only `<` and `>` change: freed (they stepped through the chips). `/`, `?`, ⌘/, ⌃⌘S, ⌘I, j / k, ↩ stay; ↩ on a queued branch opens the session that lands it. No new keys.

## Deviations from the boards

- **⌘B at 640 (round 1).** `rounds/r1-Drawer-640-MateLight` and `rounds/r1-Dir-Session` say "⌘B sessions"; ⌘B is Toggle Chat, the sidebar is ⌃⌘S (`docs/shortcuts.md`). The final boards say "⌃⌘S sessions".
- **Top bar is the native toolbar, not 28 pt.** The boards draw the window top bar 28 pt high with 18 pt pills (from the seed CH-A-1280). The app went back to the native `NSToolbar` `.unifiedCompact` (40 pt on this Mac, 22 pt pills; `design/features/compact-session-header/rules.md` § Round 2, pick N, 27 Nov 2026). Build with the native bar: everything under it moves down by the difference; the sidebar, header, composer and status bar rules here do not change. The user reminded of this on 28 Nov 2026.
- **Names on the boards.** Some full titles behind truncated rows ("Сбой сборки превью", "Land gate: the first land"), "Mac Studio" on the phone and "2 more gates" are the designer's fill-ins, not data.

## Where it lands (agent's note, not the designer's)

The rule of each row word, the Needs you group and the queue words is decided in the Go plugin and sent as fields; the Mac and the phone render them (CLAUDE.md). Each slice updates `docs/agents.md` and, for keys, `docs/shortcuts.md` in the same commit.

- **a · Tree** (`plugins/agents/sidebar.go`, `inbox.go`; Mac tree renderer; Companion list): no chip row and no filter state; the Needs you group as above; home rows with `pointer: "asks"`; row detail only for the words in § 3; activity in the tooltip; status bar loses its needs-you item; `<` `>` freed.
- **b · Land queue in the dock** (`plugins/agents/landrows.go`, `queue_view.go`; dock renderer; phone Land gates row): Land gates rows gain `queue[] {branch, pr, position, state, landerSessionId}`; the tree's "Landing into" group goes.
- **c · Header + popover** (`plugins/agents/view.go` `header`, `headerDetails`; `client/Clubmate/SDUI/ContentViews.swift` `HeaderNodeView`): caption removed; popover fields activity, branch, landing?, context, limits; read-only.
- **d · Composer chip** (`plugins/agents/view.go` composer; `client/Clubmate/SDUI/ComposerView.swift`): one chip, one menu with three sections, `nonDefault` per part paints it amber; the / @ hint as placeholder only while messages = 0.
- **e · Status bar hints** (`client/ClubmateKit/Sources/ClubmateKit/PaneFocus.swift`, the status bar view): only ? keys / ⌘/ keys / ⌘K; ⌃⌘S sessions at 640; 7 d only at ≥ 75%.
- **f · Waiting doc look** (`plugins/agents/sidebar.go`, the session's `docsWaiting[] {path, title}`; header chip; phone subtitle): after the behaviour branch lands.
