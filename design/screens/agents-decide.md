# Needs you

Baseline ee3868404. Sources are plugins/agents/decide*.go and internal/asking.
The Mac page and phone panel share the decision view.

| State | Controls and result before migration |
| --- | --- |
| Waiting | Oldest first, count remaining, workspace or session, icon, heading and detail. Back returns to the source. Later sets a request aside. Open goes to the source. |
| One card, opened on the Mac from its row in Needs you of Agents, with ⌃⌘J, from the bell or from a notification | Only the request of this card, over the page that was open. No count, no Later, no other workspaces. An answer closes it and the page before comes back. Open card goes to Factory. |
| Session | Permission options, question fields and links, ask document, text reply, browser, connect, landing review and graph run or trust decision. Some actions need the Mac. |
| Factory | Show the card, waits, documents, changes and discussion. Approve, ask, send back to a step with a note, discuss or open review. A failed read can be retried. A card of an epic has the link "Epic #‹n›" beside its name on the Mac, the iPhone and the iPad; it opens the page of the epic. |
| Review row of a gate or a landing | Mac: "Review changes" or "Open ‹editor›" with the size, key R. No row when no review tool is chosen. iPhone, iPad: no row; a gate says "Changes · ‹size›" in muted text under the documents, nothing while the size is read or unknown, and the hint of a landing does not speak of Review. |
| Answered elsewhere | Show the result when known. Next moves past it. A failed send keeps input and shows the reason. |
| An agent suggests closing a card | Heading "Close this card?", the reason as normal text under it, Open card. Close and Keep and restart are on the card. |
| A card, a run, a gate, a document or another workspace, opened from here on the iPhone and the iPad | The page opens over this one; Back returns to it. |
| Keys on the iPad | The same keys as on the Mac. The buttons do not show them; the answers show ⌥1 to ⌥9 only with a hardware keyboard. |
| Another person | Only the questions of the sessions: no cards, runs and new gates that wait for the owner, no other workspaces. |
| End | Show deferred requests, other workspaces and open items. Again revisits deferred requests. Open items uses the question controls. |

## A question to a person

Routes `agents.ask-form` and `agents.question`. Source: `plugins/agents/rules_question_page.go`, `question_view.go`. The Mac, the iPhone and the iPad have the same rows.

| State | Controls and result |
| --- | --- |
| Form Ask a person, no person yet | A sheet: what it is about, "Find a person" and the list (name, handle, about), the quote, the document with "Whole document" and Remove, "Your question", Cancel, Send (off) |
| Form, person picked | To ‹name› ‹@handle› with Change; "‹name› can read it until they answer or you take the question back.", or "‹name› sees only this quote." / "‹name› sees only your question." Send ⌘↩ is off while the text is empty |
| Form, nobody to ask | "No one available" |
| Form, offline or refused | The reason above Send; the person and the text stay |
| The person who was asked | "‹asker› asks you", the place, the question, the quote, the document "Read only until you answer", "Your answer", "Your answer is advice. It approves nothing.", Send ⌘↩, Later ⌥⌘L. Send and Later go to the next question, after the last one back |
| Asked in a thread of a document | "‹asker› asks you", the workspace and the document, the text, the passage as a quote, Later ⌥⌘L. iPhone and iPad: "Answer on your Mac." The Mac: Open ⌥⌘O, which goes to the passage ([docs](docs.md)), and "No reply field there? Update Clubmate on this Mac."; there the row of Needs you opens the passage at once. No field. After the access ends: no text and no passage |
| The one who asked, open | "Waiting for ‹@handle› since ‹time›", Open ⌥⌘O, the question, the quote, the document "Read only until they answer", Take back |
| Answered | "‹name› replied" (to the asker, with the answer and Next ↩ until it was read), "You replied at ‹time›" (to the person who was asked). No document |
| Taken back, or the person left | "You took this question back." / "‹asker› took this question back." / "‹@handle› is no longer here." No document |

The old pass stores the current request, deferred list, form, step and note on the server by workspace and client kind.

## Route and action checks

Open `agents.decide` with no target for the oldest waiting request. Pass
`session` and `item` for a specific request, or the Factory request id as
`item`. The phone uses `client=phone`. Each device follows the replacement
route returned by Later, Again, form, discussion agent and expansion
actions. Send back lists all available steps in Change step. Picking one
keeps the form open and saves the choice with the reason on this device.
Send checks the step against the current list before it submits the reason. The route carries the deferred ids, form and selected options.
Typed replies stay on the device until submit. The host checks the request
named by the node again on every press.

| Check | Evidence |
| --- | --- |
| A question document in Needs you | On the Mac, comments and notes can wait in the queue. On a phone or tablet, the embedded document sends the answers. TestAskDocumentAcrossClients |
| A decision in two windows produces one answer. A stale press cannot answer the next request. | TestDecisionFlowALateAnswerDoesNotDecideTheNextRequest |
| Send different answers to one question from chat and Needs you. The explicit request shows the winning value. | TestOneQuestionAnsweredFromChatAndDecide |
| Restart with a pending board permission. Answer it, restart and read the answer. | TestDecisionFlowAnswersBoardRequestAfterUpgrade |
| Reopen an answered permission or refresh a question on the phone. The row still identifies its session. | TestPhoneOpensAnsweredPermission and TestOneQuestionAnsweredFromChatAndDecide |
| A plugin cannot press a decision for the user in chat or in the sheet. | TestDecisionFlowIsForTheUserOnly and TestChatBoardPermissionRequiresOwner |
