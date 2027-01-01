# Inbox questions and Open items

Baseline ee3868404. See plugins/agents/open_view.go, open_actions.go, elicit_view.go,
family_ask.go and companion-session.md. Check with two sessions and a second device.

| Surface | Visible state and action before migration |
| --- | --- |
| Chat | Active questions show the prompt, choices, Other, text and document links. Pick or submit, decline, open a URL, ask again or continue in a document. An answered entry shows the result. |
| Permission | The title, command, caption and available options belong to the pending request. This includes a board question and secret access. The answer replaces the pending card. |
| Connect and sign-in | Choose repositories and confirm or refuse. Start or cancel sign-in. |
| Open items | Each session has a title, count, branch and age, numbered decisions, offers and overflow. Show a folded group, return to the session, convert a possible question or open an aside. |
| Answer all | Move with j/k or arrows. Pick 1–4, x for a tick, o for Other, a then a number for an aside. L defers, B files tasks, Delete refuses one, Shift Delete refuses all. Return opens the session. Command Return sends filled cards. |
| Answer all on the iPhone and iPad | The title "Open · 5 items in 2 sessions" scrolls away with the cards and then stands in the bar. A card shows the session title, then count, branch and age with Open session at the right; a branch that does not fit goes away and the age stays. Send answers is in a bar at the bottom, off until something is picked. No line of keys and no tab bar on the iPhone. |
| After a send | A decision shows its answer. An offer can start work or undo night work. Later folds the group. An empty queue says Nothing open. |

The old queue uses workspace selection, a cursor and session drafts on the host.

## Route and action checks

Open `agents.open` in the workspace. Each form has id `<session>/open`.
The device keeps the active item, checked offers, answers, Other and keyboard state.
The transcript and decision sheet use the same field names. In the folded
result, use the displayed `page:` prefix on every field, including Other,
offers and the field of each returned value. The returned id stays unchanged.

| Action | Target sent by the device | Proof |
| --- | --- | --- |
| Send in chat or sheet | `openSend` with form values keyed by `<session>/open/<item>`, `/other` and `<session>/open/next` for offer ids | TestOpenQueueUsesOnlySubmittedAnswers |
| Send answers across sessions | `openSendAll` with `{"sessions":[{"session":"s","answers":[{"item":"oi-1","other":"after lunch"}],"offers":[]}]}` | Same test, two sessions with the same item id |
| Chat buttons for Later, No, To backlog | `openLater`, `openNoAll`, `openBacklog` carry the displayed `items` array. Delete sends one id. | openButtons and openAct |
| Queue keys | On `openQueue`, send `openKey` with `session`, `items` and `key`. Use `l`, `b`, `delete` (one item), `shift+delete` (all shown), or `1`–`4` or `o` for one item after arming an aside locally. | TestOpenQueueKeyTargetsOneSession |
| Show or move | Local fold and cursor. In chat, an aside uses `openKey` on the session keys node with `items` and `key`. Open session uses the card's session id. | openEntryNode and openAct |
| Recover an interrupted answer | Select and copy the draft under its cancelled question on this device. On Mac, use ⌘C or Copy in the context menu. A repeated question opens blank. Paste the draft and press Send to answer. Answered questions show only the result. | AgentAnswerTests |
| Send from the folded result | Submit only the fields of the result form. | TestFoldedResultAcceptsItsOpenFields and TestPageReturnsToItsOwnFields |
| Permission or question | The chat node names the session and request. Its action carries the option or form. Connect also carries the displayed revision. | TestDecisionFlowALateAnswerDoesNotDecideTheNextRequest and TestOneQuestionAnsweredFromChatAndDecide |
| Take a suggestion | Merge each `returned` value into its named field locally, then send `took` with its id on the form. Only the original device can take it during the first minute. | TestPrefillSurvivesRecordRoundTripUntilTaken |

Only the authenticated owner can answer in chat or in the decision sheet. All answers need a connection. A failed action keeps the local input.

On Mac, iPhone and iPad, Send answers collects the filled choices, Other text and selected offers from each session on the Open page. Empty sessions stay out of the request. A choice belongs to the session and item together, even when two sessions use the same item number. The keyboard cursor belongs to the displayed page. A command on one row carries its session and item IDs.

When a pick expands the next question, keyboard focus follows it. After either Per workspace or Global on Where?, Delete refuses only How? and leaves the first answer ready to send. Only the grouped offers row uses the option index to choose an item ID.

On iPhone and iPad, a refused Send answers shows Already answered for four seconds if every submitted item has a recorded answer in its own session. The next question stays usable. A missing control, a withdrawn item or a partial match alone cannot dismiss the error.

On Mac the sidebar keeps the previous session highlighted when Open items opens. Selecting another question highlights its session while the queue stays open. Press A to choose an aside option. Esc cancels this choice.

The words name the agent of the session. A permission of Codex names its files: short inside the project, the full path outside it. While a permission or a question is docked, the card "Hand off to Codex?" has no keys.
