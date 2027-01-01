# Factory card, gate, Needs you, ask doc, Mac

Source: `plugins/factory/{view_card,view_card_steps,view_card_text,view_card_timeline,view_cardline,view_cardwait,view_cardwait_form,view_gate,view_dialog,view_talk,view_discuss,view_needs,view_closing,view_decided,view_documents,view_docs,view_askdoc,view_attach,view_pr,view_lands,view_ends,view_opinions,view_parts,view_review,view_waits,question,rules_keys_card,rules_keys_decision}.go`; `docs/shortcuts.md`, `docs/factory.md` § Screen. The iPhone and the iPad: `factory-card.md`.

‹…› is a value.

## Card

| Today | Place |
|---|---|
| Expand parts, route steps and visits, or select a point in history | The Mac window keeps its own choices. |
| "#‹n›", state word (Needs you, Stuck, Waits for a card, At usage limit, Queued, In progress, Draft, Done, Won't do and its reason), title; "Part of #‹n›" on a part | header |
| Review changes (R) with "Hide the reviews" while its list is open; Open in Agents (O), Timeline (F) | header, ••• |
| Move (S), Edit (E), Priority (P), Wait for a card; a part has only Edit there. While the step of a part waits for you and no agent asks, its question block has Move (S), with the steps of the part without Done | header, ••• |
| Attach (L), Copy link (⇧L); not on a part | header, ••• |
| Revert on a card that landed; Leave out on a part (W); Won't do (W) | header, ••• |
| Title, whole, at most three lines; the first lines of the description while the agent works | body |
| State line: what goes on now, how long, the last line of the session; the button of the state | body |
| Question: options ⌥1…9, Other, Next, Send ⌘↩, Ask in a doc ⌥D; "Move" when the step asks with no question | body |
| Ask doc: Open doc ⌥Q; Undo ⌘Z and Send now while the answers are held; Say why, Reopen; Ask again ⌥1, Answer here ⌥2 | body |
| Gate waits: "Open to approve" (↩), Discuss or Open discussion | body |
| Stuck: Try again ⌘↩, By hand, To the Analyst, Move; with a branch that is gone also Another branch or Branches | body |
| Suggested closing: Close #‹n› (W), Keep and restart (B), a note for either | body |
| Won't do: who, when, why, and Bring back (B) | body |
| Done: Merged into ‹branch› or Done, commit, time, count of parts and lines, "reverted" | body |
| Pull request block: Open on ‹host›, Check now, Try again, Send back (B), Won't do (W), Merge | body, only with a pull request |
| Take it back (G) after your own approval; Make this gate apply (Y) on a gate that was skipped | body, right column |
| Queued: the cards that hold the agent, at most ten and "Show ‹n› more"; the offer to raise the count of cards | body |
| Waits for: each card with Change and Start now; Awaited by: cards that wait for this one | body |
| "Merges into ‹branch›, not ‹branch›" when the card has its own branch | body |
| Votes and opinions of experts: a row opens and folds; Show session (O), Continue without ‹expert›… (X); Decide it yourself (V) | body |
| Why it is here: who sent the card back, from where, the round, the note, Open chat | body |
| Parts: ↩ opens the part or the finished parts; Answer, Try again ⌘↩, Leave out; Go on with the parts; a planned part opens its text | body |
| Documents · ‹n›: the last versions, "Show ‹n› more files", "Show all files and versions", "Show less"; a file with no copy says why | body |
| Decisions · ‹n›: a row opens the question, the answer, the reason, what was rejected, its files, Show in thread; "Show ‹n› more decisions" | body |
| Attached to: a row opens the wiki page, the card or the task; row menu Detach; "Show ‹n› more" | body |
| Thread · ‹n›: the last post and each one that waits for an answer; Ask or Ask again (⇧Q), Ask someone else; Open timeline | body |
| Question of an agent to a person: name of the agent, the question, "Waiting for @‹handle› since ‹time›" and Take back (the owner; a person for their own question). One card for each while the step waits for it; the thread leaves it out then | body, else Thread and Timeline |
| "Waits for ‹name› and ‹name›" while the step waits for people: no warning colour | tile, header, state line, route |
| Under a question to a person that ended: "@‹handle› replied at ‹time›", "The question to @‹handle› was taken back", or why it could not go out. The reply is a post of "‹Name› @‹handle›" | Thread, Timeline |
| @ in the thread field: list of People (name, @handle, about) and Agents (roles). The line over the field: "The next step gets it. Use @ to ask a person or an agent now."; with a person "Only ‹name› gets a notification. Everyone on ‹board› can read the question and reply."; with two "A question goes to one person. Leave @‹handle› or @‹handle›." With no person to ask: the list has only Agents, and the words name only agents. With no agent either, or a closed card, there is no list and no word about @ | bottom |
| About this card: Description; on a part also Lines, Builds on, Needed by, Files | body |
| Write to thread on the card and Timeline. T, ⇧2 (@) or a click opens and focuses the field locally, including offline. Esc folds the draft and returns keys to the same page. Post to thread ⌘↩ and Close | bottom |
| Route with the steps, times and spend (at work), or From, Now, Next; sessions of a step; All steps; On the board; show or hide the session (⌘B) | right column from 1,116 pt; a narrower window has it under the fold "Route, time and spend" |
| J, K and ↩ go over the rows of experts, parts, documents, decisions and places | body |
| D: done; Esc: close the form, then back; ⌘[: back | card |

## Forms of the card

| Today | Place |
|---|---|
| Move to a step: the steps of the board, "Why (optional)", what stops when the card has parts at work; Move ⌘↩, Cancel | on the card, above the state |
| Edit: Title, Text, Merge into (a list of branches, Another branch opens a text field); fixed when work has started; Save ⌘↩, Cancel | on the card, above the state |
| Priority: No priority, Low, Normal, High; a pick saves | on the card, above the state |
| Wait for a card: filter, at most ‹n› open cards; then Card, From ‹step›, what happens; Wait ⌘↩. With waits: check list, Add, Save | on the card |
| Attach card #‹n› to: search, Mentioned in this card, Recent wiki pages; with a search Wiki pages, Cards, Tasks; "Show more"; a row that cannot be picked says why | on the card |
| Stop work on #‹n›?: Stop and close; Leave out ‹part›?; Continue without ‹expert›? | on the card |
| Ask: the comment, the agents that worked on the card ⌥1…9, Ask ⌘↩ | bottom, in place of the thread field |
| Discuss: agent, model, effort, what to discuss; Discuss ⌘↩ | on the card |
| Review: the whole change and each saved view | on the card, on the gate |

Move, Edit and Discuss keep the draft on this Mac while the user changes a step, a branch or an agent. Save checks the original title, text and branch for Edit and the original list for Change. If another device changed them, the form stays open with the draft and shows a refusal.

## Gate

| Today | Place |
|---|---|
| "#‹n›", state, title, Open card | header |
| Who decides, the question, the title, why only this person decides, the vote line | body |
| What changed since the last look; notes of the discussion; the talk about this decision with Show all | body |
| Documents to approve, Review changes with files and lines, Result or Summary with parts that fold | body |
| The page of the changes: Back chip "Gate" or "Card" (⌘[, Esc) and the title; Back goes to the page that opened it | header |
| A document of the gate opens over it. Esc closes the document and the gate stays, with the cursor where it was | panel over the page |
| Votes, opinions, cards that wait; Thread, Description; Ask in thread (Q) | body |
| ‹n› cards wait here, oldest first; a row opens the gate of that card | body, when more than one |
| Approve (A) with the words of what follows (next step, merge, pull request); warnings: the merge settings changed, commits not on the host, sign-in | bottom |
| Discuss (C) or Open discussion; Send back (B) | bottom |
| Ask: who gets it, notes, Ask ⌘↩ | popover on the button |
| Send back to: steps ⌥1…9, "‹n› earlier steps", "Show ‹n› more steps", "What must change?"; Send back ⌘↩ | popover on the button |
| Picking a step or showing earlier steps keeps the reason in the same form. A discussion note fills the reason only for the revision that opened the form | Send back |
| The card left the gate: "#‹n› left this gate · now at ‹step›"; the other cards that wait | body |
| No card waits: the rule of the gate, "No card waits here now" | body |
| V: the first document; R: review; ⇧Q: ask about your comment | gate |

## Timeline, All steps, Description

| Today | Place |
|---|---|
| All entries or Moves only (F); Show earlier, Show later; days; a row of votes or opinions opens; the thread field; Ask | page |
| Table of steps with times, spend, sessions; the bar of time; the bar of spend; Make this gate apply (Y) | page |
| Description and Accept when | page |

## Ask doc

| Today | Place |
|---|---|
| The doc of the agent with its questions and Send; back to the card ⌘[ or ⌥Q; after Send the card opens; a new round takes the place of the doc | page |
| Back in the header | Save the focused field first, then return locally to the card, including offline. |
| Comment or note while offline | Cancel in the queue restores the draft to its field. Retry uses the same request ID. |
| A link to a file of the card opens the editor; a file outside the worktree is refused | page |

## Needs you and Stuck

| Today | Place |
|---|---|
| Title with the count of cards | header |
| Cards that wait for the user, oldest first; then Stuck | list at the left |
| The picked card: title, board, who waits, since when, question, summary, documents, and the button of the kind (Answer, Decide, Check …) | right |
| Suggested closing: Close, Keep and restart, note, on the spot; the answered card stays in the list, dimmed, with its word and Bring back, until the page closes | right |
| Ask doc: the same buttons as on the card, on the spot | right |
| Tab goes between the list and the button | page |
| Nothing: "Nothing waits for you"; "No card is stuck" | page |

## Empty, gone

| Today | Place |
|---|---|
| A card that is gone: "This page is gone" | page |
| A refused action: a banner with the reason | banner of the window |

## Reading decisions offline

The saved card includes the reasons, answers and rejected options for all
decisions. Show more, Show less and opening a row work on this device.
The open row and list length survive restart. The address and the Post to
thread draft stay the same.

If the connection drops with a decision popover open, the popover explains why submission is unavailable. Neither a click nor ⌘↩ submits. The note stays editable and sending requires an explicit action after reconnect.

## For a person who is not the owner

‹name› is the person, or "the owner". The owner sees no change, except where another person is named.

| State | What the page shows |
|---|---|
| The card or gate waits for the reader | "Needs you" with the warning colour, all buttons |
| It waits for somebody else | "Waits for ‹name›" in the header, state line and route, no warning colour; the question as plain text |
| Gate of another person | "If ‹name› does not answer by ‹time›, ‹model› decides." or "Only ‹name› decides"; Open card, Thread and Ask in thread (Q). No Approve, Discuss or Send back, and none of their keys |
| Last gate, no right Merge changes | "You need Merge changes to decide here." over disabled Discuss, Send back and Start merge |
| No right Read code and sessions | No Review changes, Open in Agents, session links, file names, time or spend. The fold is "Route", the row is "All steps". A document, of the card or of the gate, opens as its own page: header with the title and a way back (⌘[) to the card, then the text. Its row shows only the name of the file; links to other files open nothing |
| Observer | No Move, Edit, Priority, Wait, Attach, Won't do, no thread form and no line or empty strip in its place, no list "For you to check" in the result of a step; Timeline and Copy link stay |
| Participant | No Edit and Priority. No Attach, no Detach and no Make this gate apply: only the owner has them. No Open to approve at a gate that they may not decide |
| No team key | Move, Try again and Send back stay; a press says "‹Action› needs the team key." Under the message field: "The next step gets it. Asking an agent needs the team key.", with "Use @ to ask a person." when a person can be asked. At a gate, instead of the choice of an agent: "Asking an agent needs the team key. #‹n› stays at ‹step›." |
| Post with @role and no team key | "Posted. Waking @‹role› needs the team key." under the post, on the card and on the page of the gate |
| Needs you | Only cards that wait for the reader; Stuck only with cards of boards where the reader may act |
| The card moved to a board the reader does not see | The page says it is gone |
