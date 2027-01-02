# Factory card, gate, Needs you, ask doc, Mac

Source: `plugins/factory/{view_card_page,view_card_accept,view_card_details,view_card_menu,view_card_steps,view_card_text,view_card_timeline,view_cardline,view_cardwait,view_cardwait_form,view_dialog,view_talk,view_discuss,view_needs,view_closing,view_decided,view_documents,view_docs,view_askdoc,view_attach,view_pr,view_lands,view_ends,view_opinions,view_parts,view_review,view_waits,question,rules_stages,rules_keys_card,rules_keys_decision}.go`; `client/Clubmate/SDUI/CardNodeViews.swift`; `docs/shortcuts.md`, `docs/factory.md` § Screen. Design: `design/features/factory-card-simple/`. The iPhone and the iPad: `factory-card.md`.

‹…› is a value.

## Card

One column, at most 720 pt wide, in the middle of the window. ⌘B shows the session beside it. No key is printed on the page; ⌘/ lists them.

| Today | Place |
|---|---|
| "#‹n›", "Epic #‹n›" (a link; no gap without one), state word (Needs you, Stuck, Waits for a card, At usage limit, Queued, In progress, Draft, Done, Won't do and its reason); "Part of #‹n›" on a part | header |
| •••: Details, Send back (B), Ask in thread (Q), Open session (O), Review changes (R) | header |
| •••: Move (S), Edit (E), Priority (P), Wait for a card (H), Attach (L), Copy link (⇧L); none of them on a part, which is only read | header |
| •••: Revert on a card that landed; Won't do (W), not on a part; on Accept and land of an epic it opens the sheet of the epic (`factory-epic.md`) | header |
| Question: "‹agent› asks" with Open session, options ⌥1…9, Other, Next, Ask in a doc ⌥D at the left, Send ⌘↩ at the right; "Move" when the step asks with no question | first on the page |
| Ask doc: Open doc ⌥Q; Undo ⌘Z and Send now while the answers are held; Say why, Reopen; Ask again ⌥1, Answer here ⌥2 | first on the page |
| Stuck: the reason, Try again ⌘↩, Take it by hand, To the Analyst, Move; with a branch that is gone also Another branch or Branches | first on the page |
| Suggested closing: Close #‹n› (W), Keep and restart (B), a note for either | first on the page |
| Title, whole; What, Why and How, each at most 160 characters. A card without them: the first paragraph of its text, three lines at most, with an arrow; a paragraph that ends with a colon takes the next one with it; a click opens the full text | page |
| Stages: one for each column with a step, without Done: passed, skipped, now, ahead, "Round ‹n›" after a way back. A long name breaks with a hyphen | page |
| One sentence of now: what the agent says, what its step said last, why the card came back, or what it waits for | page |
| The agent with "Open session ↗": one click on the row opens the session, also a closed one that can be read. Plain text with no session or no right. While an agent merges the card, the row names the agent that leads the merge; no row when its session is not known | page |
| Documents: the newest ones; a row opens the copy of Clubmate | page |
| Won't do: who, when, why, and Bring back (B) | page |
| Done: "Merged into ‹branch›" in green or Done, time, commit, "reverted"; What changed with "‹n› files · +‹a› −‹b›", Not done, After the merge | in place of What, Why and How; a card whose last step told no result keeps them, or the first paragraph, above |
| "‹n› files · +‹a› −‹b›" opens the list in its place: 8 files, then "Show ‹n› more files"; name, folder, lines, New, Deleted or Renamed. At an acceptance a row opens the review at that file | beside What changed |
| The approval that a model made for you: who, when, Take it back (G) or Revert; after the landing too | page |
| Pull request: checks that failed with links, remarks, files that were not committed; Open on ‹host› (V), Check now, Try again, Send back (B), Won't do (W), Merge; the pull request of a revert | page, only when it is so |
| A gate that was given back while the card is at another step: its question with Decide | first on the page |
| Queued: the cards that hold the agent, at most ten and "Show ‹n› more"; the offer to raise the count of cards | page |
| Waits for: each card with Change and Start now; Awaited by: cards that wait for this one | page |
| "Added by ‹name› · ‹reason›" on a card of an epic that is not from the first list | page |
| At the acceptance of a list of cards: the cards in their order, where they land and why, Approve; at the last check of an epic also Add card and "Close the epic as it is" | page |
| "Merges into ‹branch›, not ‹branch›" when the card has its own branch; in an epic with a shared branch the second one is the base of the epic | page |
| Votes and opinions of experts: a row opens and folds; Show session (O), Continue without ‹expert›… (X); Decide it yourself (V) | page |
| Question of an agent to a person: name of the agent, the question, "Waiting for @‹handle› since ‹time›" and Take back (the owner; a person for their own question). One card for each while the step waits for it; the thread leaves it out then | body, else Thread and Timeline |
| "Waits for ‹name› and ‹name›" while the step waits for people: no warning colour | tile, header, state line, route |
| Under a question to a person that ended: "@‹handle› replied at ‹time›", "The question to @‹handle› was taken back", or why it could not go out. The reply is a post of "‹Name› @‹handle›" | Thread, Timeline |
| @ in the thread field: list of People (name, @handle, about) and Agents (roles). The line over the field: "The next step gets it. Use @ to ask a person or an agent now."; with a person "Only ‹name› gets a notification. Everyone on ‹board› can read the question and reply."; with two "A question goes to one person. Leave @‹handle› or @‹handle›." With no person to ask: the list has only Agents, and the words name only agents. With no agent either, or a closed card, there is no list and no word about @ | bottom |
| J, K and ↩ go over the rows of experts and documents; D: done; Esc: close the form, then back; ⌘[: back | card |

## Details

Groups that open in place. This Mac keeps which ones are open. A group with nothing in it is not there.

| Today | Place |
|---|---|
| "Details" with "#‹n›", state and •••; "‹ #‹n›" back to the card (Esc, ⌘[); the title | header, top of the page |
| Parts of an old card, only to read: title, state, and only the columns with a number, "Lines planned" and "written" (one alone: "Lines planned" or "Lines written"); ↩ opens the part or the finished parts. On a part: Lines, Builds on, Needed by, Files | Parts |
| Decisions · ‹n›: a row opens the question, the answer, the reason, what was rejected, its files, Show in thread; "Show ‹n› more decisions" | body |
| Thread: Write to thread (T, ⇧@), ⌘↩ posts, the draft stays; the last post and each one that waits for an answer; Ask or Ask again (⇧Q), Ask someone else; the talk about the decision | Thread |
| Timeline (F): the newest entries; Moves only; Show earlier opens the page Timeline | Timeline |
| The steps with times and spend, the sessions of a step, the bar of time and of spend; Make this gate apply (Y); On the board | All steps |
| The text and Accept when | Description |
| Attached to: a row opens the wiki page, the card or the task; row menu Detach; "Show ‹n› more" | Attached to |
| Each document with its versions and what came of it; "Show ‹n› more files", "Show less"; a file with no copy says why | All files and versions |
| J, K and ↩ go over the rows | page |

## Forms of the card

| Today | Place |
|---|---|
| Move to a step: the steps of the board, each under its own name, "Why (optional)"; Move ⌘↩, Cancel | on the card, above the state |
| Edit: Title, Text, Merge into (a list of branches, Another branch opens a text field); fixed when work has started; Save ⌘↩, Cancel | on the card, above the state |
| Priority: No priority, Low, Normal, High; a pick saves | on the card, above the state |
| Wait for a card: filter, at most ‹n› open cards; then Card, From ‹step›, what happens; Wait ⌘↩. With waits: check list, Add, Save | on the card |
| Attach card #‹n› to: search, Mentioned in this card, Recent wiki pages; with a search Wiki pages, Cards, Tasks; "Show more"; a row that cannot be picked says why | on the card |
| Stop work on #‹n›?: Stop and close; Continue without ‹expert›? | on the card |
| Ask: the comment, the agents that worked on the card ⌥1…9, Ask ⌘↩ | in place of the page's buttons, or under the post in Thread |
| Discuss: agent, model, effort, what to discuss; Discuss ⌘↩ | on the card |
| Review: the whole change and each saved view | on the card |

Move, Edit and Discuss keep the draft on this Mac while the user changes a step, a branch or an agent. Save checks the original title, text and branch for Edit and the original list for Change. If another device changed them, the form stays open with the draft and shows a refusal.

## Acceptance

It stands on the page of the card. A link to the gate page of before opens the card. Only an epic that asks is answered at that address; its page has the row Decide (`factory-epic.md`).

| Today | Place |
|---|---|
| The question ("Approve the design?", "Approve the plan?", "Merge into ‹branch›?"), until when and who decides after that, why only this person decides, the vote line | first on the page |
| "Your yes is gone" and what changed since; the note of the discussion; what to check before the merge | page |
| Title, What, Why, How; votes; What changed with the count of files; Not done; After the merge; the pictures before and after; Documents; opinions; the cards that it waits for | page |
| ‹n› cards wait here, oldest first; a row opens that card | last on the page, when more than one |
| Warnings: the merge settings changed, commits not on the host, no access | right above the buttons |
| Discuss (C) or Open discussion; Review (R): the code at the last gate, else the document that the gate asks about, no button with neither; at the right Approve (A), at the last gate Start merge, Approve and open PR or Approve and update PR #‹n› | bottom, always in view |
| Ask in thread: who gets it, notes, Ask ⌘↩ | dialog over the page |
| Send back to: steps ⌥1…9, each under its own name, "‹n› earlier steps", "Show ‹n› more steps", "What must change?"; Send back ⌘↩ | dialog over the page |
| Picking a step or showing earlier steps keeps the reason in the same form. A discussion note fills the reason only for the revision that opened the form | Send back |
| A press on a page from before a new round: a banner says that the card changed, and the page shows the new question | page |
| The page of the changes: Back chip "Card" (⌘[, Esc) and the title | header |
| A document opens over the page. Esc closes it and the card stays, with the cursor where it was | panel over the page |
| V: the first document; ⇧Q: ask about your comment | card |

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
| The picked stuck card or epic: the whole title and the whole reason, once, at any length; its row in the list keeps the short words | right |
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
| The card waits for the reader | "Needs you" with the warning colour, all buttons |
| It waits for somebody else | "Waits for ‹name›" in the header, state line and route, no warning colour; the question as plain text |
| Acceptance of another person | "If ‹name› does not answer by ‹time›, ‹model› decides." or "Only ‹name› decides"; Ask in thread (Q) in •••. No Approve, Discuss or Send back, and none of their keys |
| Last gate, no right Merge changes | "You need Merge changes to decide here." over disabled Discuss and Start merge; no Send back in •••. Review works with Read code and sessions |
| No right Read code and sessions | No name of a branch: "Merged", "Merge?" and the texts about a pull request or a missing branch stand without it, also in the header, on tiles and in Needs you; only Edit, where the branch is chosen, keeps the names. No Review, Open session, session links, count of files, file names, time or spend. A document, of the card or of the gate, opens as its own page: header with the title and a way back (⌘[) to the card, then the text. Its row shows only the name of the file; links to other files open nothing |
| Observer | No Move, Edit, Priority, Wait, Attach, Won't do, no thread form and no line or empty strip in its place, no "Check before you merge" and no "After the merge"; Timeline and Copy link stay |
| Participant | No Edit and Priority. No Attach, no Detach and no Make this gate apply: only the owner has them. No buttons at a gate that they may not decide |
| No team key | Move, Try again and Send back stay; a press says "‹Action› needs the team key." Under the message field: "The next step gets it. Asking an agent needs the team key.", with "Use @ to ask a person." when a person can be asked. At a gate, instead of the choice of an agent: "Asking an agent needs the team key. #‹n› stays at ‹step›." |
| Post with @role and no team key | "Posted. Waking @‹role› needs the team key." under the post |
| Needs you | Only cards that wait for the reader; Stuck only with cards of boards where the reader may act |
| The card moved to a board the reader does not see | The page says it is gone |
