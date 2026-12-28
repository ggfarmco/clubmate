# Needs you

Baseline ee3868404. Sources are plugins/agents/decide*.go and internal/asking.
The Mac page and phone panel share the decision view.

| State | Controls and result before migration |
| --- | --- |
| Waiting | Oldest first, count remaining, workspace or session, icon, heading and detail. Back returns to the source. Later sets a request aside. Open goes to the source. |
| Session | Permission options, question fields and links, ask document, text reply, browser, connect, landing review and graph run or trust decision. Some actions need the Mac. |
| Factory | Show the card, waits, documents, changes and discussion. Approve, ask, send back to a step with a note, discuss or open review. A failed read can be retried. |
| Answered elsewhere | Show the result when known. Next moves past it. A failed send keeps input and shows the reason. |
| End | Show deferred requests, other workspaces and open items. Again revisits deferred requests. Open items uses the question controls. |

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
