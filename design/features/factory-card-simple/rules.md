# Factory: a simpler card, acceptance and board

Approved by the user on 1 Jan 2027. `final.html` has the approved screens (drawn by Astra): five before and after pairs, the Mac, the iPhone and the iPad, the special cases and the full list of what stayed, moved and went away. Its boards, cards and names are made up.

The request of the user: the board and the card are overloaded, and what does not help the user is noise. A card answers four things: what, why and how in short; who works on it, one press away; its documents; where it stands. Acceptance says what it wants, gives the context, and has Discuss, Review and the button that accepts.

## Decisions

### A card at work

- The header has the number, the link to its epic when it has one, and the state.
- Under the title stand What, Why and How, up to 160 characters each. The Analyst writes them; How is renewed after the plan. A card without them shows the first paragraph of its text.
- The stages are the columns of the board that hold steps, not the steps. A check is passed, a dash is skipped, a ringed circle is now, a return arrow comes with "Round N". On a phone that cannot fit them in one row they take the fewest rows, split evenly.
- Under the stages stands one sentence of now, up to 120 characters, which the agent writes at the end of each step. The live line of a working agent takes its place.
- The row of the agent opens its session in Agents. The same action in ••• has the same name.
- Documents hold the newest design page and the newest plan, in every state that has them. Older versions are in Details.

### Acceptance

- It is the same page of the card. The second page behind "Open to approve" and "Open card" is gone, and old links open the card.
- On top: the question ("Merge into main?", "Approve the design?"), then the deadline, who decides after it and what follows. Only these are amber.
- "Check before you merge" stands there only when a check is needed. Then: the title, Why, What changed with the count of files and lines, Not done, After the merge, the screenshots, Documents.
- The foot has Discuss, Review and the main button. Review opens the design page at a design gate and the code changes at the last gate. A real warning stands above the buttons. The line about the last confirmation is gone. A design gate keeps "Next: ‹stage›" and shows What, Why and How.
- A question, a stuck card with its ways out, a wait for another card, a pull request and the merge queue show only when they happen, on top or in place of the sentence of now.

### The count of files opens the list

- "6 files · +214 −88" is a button with a chevron. It opens the list in place: the first 8 files, then "Show N more files".
- A row has the name, the folder, the added and removed lines, and New, Deleted or Renamed as a word.
- At acceptance a row opens Review at that file. On a closed card, whose worktree is gone, the list stays to read: Factory stores it before the cleanup.

### Details and the menu

- Details is one page behind •••, with folded groups, the same on every device: Decisions, Thread with its field, Timeline, All steps with time and cost, Description with Accept when, Attached to, All files and versions.
- The menu: Details, Send back, Ask in thread, Open session, Review changes, Move, Edit, Priority, Wait for a card, Attach, Copy link, Revert, Won't do. Send back is also in Discuss.

### The board

- A tile has the title, the number, the link to the epic and the name of the agent. The name opens the session and the link opens the epic; the rest of the tile opens the card. Each has its own VoiceOver action.
- Needs you: the question first, then the number, the stage and the title. Blocked: the stage and a short reason. Where the column already says the stage, the tile does not.
- A tile has no Answer, Decide or Open button. Empty columns stay narrow rails.

## Limits

- The rights of each action and its keys stay. No key is printed.
- Parts of a card go away with the epics (`design/features/factory-epics`). A closed card keeps its list of parts to read.
- "Into epic/…" shows only for a shared branch.
