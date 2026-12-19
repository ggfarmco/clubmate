Round 6 for the Factory: how it fits the rest of Clubmate. Keep r1–r5 as they are; new page "r6", at most 3 boards, one per direction. The final set (r5) drew the Factory screen itself. The user now asks (translated): "How does it fit the whole app: our shared inbox and the other agents? Should agent sessions show that something waits for you, how is it linked, how does it talk to other sessions? Can it work with nvim, open things there? I am not sure about all this. I think it is a fully separate plugin, but who knows. From the agents' side there should be some link, because graphs, cron jobs and triggers can all be used."

WHAT EXISTS TODAY (do not redesign it, connect to it):
- Needs you: decided once in the agents plugin per session (needsYou); shown as the "Needs you" group in the Agents sidebar, "N need you" in the status line (a popover lists them), ⌃⌘J next that needs you, notifications and phone pushes. r5 already: ⌃⌘J walks one queue of sessions and cards; Agents keeps "Needs you · sessions without a card" and lists card sessions in a "Factory cards" group with ⌘[ back to the card.
- Notifications inbox: the bell (⇧⌘I) lists notifications (needs-input, permission, question, done, stuck, info) from agents, hooks, scripts (cm notify); the phone has an Inbox tab.
- Hub: agent sessions talk in channels: family (a session tree) and workspace (all open agent sessions); a plain post wakes nobody, @session wakes it; the user is not a member. r5: the card thread is where a card's team talks; a live board change reaches the card's agent "through the messaging hub".
- Cron: jobs that call an agent-visible command on a schedule (e.g. start a session, run a graph). Triggers: on a bus event from a plugin (e.g. agents.turn, git.landed, cron.ready) call a command; they chain. Graphs: a team of sessions wired by edges (each edge is a trigger), with role nodes, back edges, a round cap and Needs you; built-in graphs: Opus review, gate graphs, nightly, design check.
- Land gates and the land queue: the way to main (the Factory's last step calls git_land; land gates still run).
- nvim: the Neovim screen, one nvim per worktree; editor.open opens a file; "Open review" shows a session's diff in nvim (diffview, review comments sent back to a session). Rule: anything an agent, cron, trigger or the phone does never moves the Mac's screen or focus; it offers a card instead.
- One plugin = one screen; ⌘1…⌘9 dock slots.

MAKE 3 DIRECTIONS THAT DIFFER IN HOW TIGHTLY THE FACTORY IS LINKED:
A · Separate, thin seams: the Factory is its own world; only the shared signals cross: one Needs you count and queue, the bell, the "Factory cards" group in Agents. No nvim, no cron/trigger/graph hooks beyond what a session already can do.
B · Linked where the user already looks: an Agents session that works for a card shows the card and its step in its header and tree row ("for #1407 · QA step"); the status-line popover and the bell group Factory items by board; from a card the user opens its worktree diff in nvim ("Review in nvim") and nvim review comments go back to the card's thread; card threads and the hub: the card's agents get board changes and @-mentions as hub messages.
C · The Factory as part of the automation: the Factory publishes events (card moved, gate waits, card done, board changed) that triggers can fire on; cron can bring cards (e.g. a nightly job files bug cards to Bugs); a board step can be filled by a graph (e.g. the Opus review graph as the Reviewer); Cron, Triggers and Graphs screens show their Factory links. Plus the seams of B that C needs.

EACH BOARD SHOWS (Mac 1280 Mate dark unless noted), with a caption per frame:
1. A map of the seams: Factory ↔ Agents, inbox/bell, status line, ⌃⌘J, hub, nvim, cron, triggers, graphs, land queue, phone; each seam marked "kept as today", "new" or "not linked".
2. The status-line "N need you" popover and the bell inbox with Factory items next to session items.
3. The Agents screen: a card session's tree row and header, and a session with no card.
4. nvim: what the Factory opens there, or "nothing" (for A).
5. Cron, Triggers or Graphs screens: what the Factory adds there, or "nothing".
6. The phone: Inbox tab and Needs you with cards and sessions together.
Mark clearly what the user must decide. Keys: none of ⌘J, ⌘R, ⌥⌘A; ⌘1…⌘9 stay dock slots; Mac buttons print no key.

In your reply: your pick with a reason, and for each seam whether you think it is worth it.
