# Factory epics

Approved by the user on 1 Jan 2027. Built with card #101. `docs/factory.md` § Epics says how it works, `architecture.md` why it is built so, the passports `design/screens/factory-epics.md` and `design/screens/factory-epic.md` what stands where. `final.html` has the approved screens (drawn by Astra): five before and after pairs, the Mac, the iPhone and the iPad, the special cases and the full list of what appeared, went away and moved. Its boards, cards and names are made up.

## Decisions

- A card that is too big for one change becomes an **epic**: no step, no agent and no code of its own. It keeps its number, the user's words, documents, decisions, thread, time and cost. Its work is ordinary cards with their own numbers, route, QA and landing.
- The user approves the list of cards and the way they land once: Approve, Discuss, Send back. The first list has 2 to 20 cards, the card Accept and land included. Bigger work goes in stages, and the list names the next one.
- Two ways to land, one per epic. **Each card in main** (the default). **A shared branch** `epic/<number>-<slug>`, for work that is useful only as a whole: its cards land in it and ask nobody, and the last card, **Accept and land**, merges the board's branch in, checks the whole and lands it as one commit by the Merge settings of the board.
- The user and agents add new and existing cards while the epic runs. An agent gives the reason, which stands on the card and in the thread of the epic, and asks first when the card is outside the approved request. A card added while Accept and land works sends it back to waiting, and its check starts again.
- With each card in main the Analyst compares the result with the request at the end. After the third check with a gap still open it asks in Needs you.
- Parts inside a card are gone. A closed card keeps its list of parts to read.

## Screens

- **Epics** is one entry of the Factory sidebar on the Mac and of the first page on the iPhone and the iPad, under Needs you, Stuck and Daily retro. It covers all boards that the reader may see, with the reader's own counts. Groups: Needs you, In progress, Checking, Done (folded).
- **The page of an epic**: the request, "6 of 11 cards done" with Add card, the branch and where it lands, the cards by state, documents, decisions, thread, time and cost by card.
- **The board** has only ordinary cards. A card of an epic has the link "Epic #201" beside its number, and "Into epic/201-catalog" when it lands in the shared branch.
- **A question or a stuck card** of an epic keeps its place in Needs you or Stuck and also stands under its epic. It counts once.
- The destination is the real branch of the board, not always `main`.
- A card that cannot join an epic is listed with the reason: its code started from another branch, or it is on another board.
- Won't do on an epic first lists the open cards that close with it. The shared branch stays in git.
- A reader with no right to add cards has no Add card. Time and cost need the right to read code and sessions.
- Full titles: a title wraps and is never cut. No button prints a key.
