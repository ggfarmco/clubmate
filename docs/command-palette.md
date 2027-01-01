# ⌘K

⌘K on the Mac finds sessions, tasks, cards, wiki pages, docs and commands of the current workspace by name, and opens what you pick. The phone has no ⌘K. ⌘K does not search inside texts: `search.workspace` stays a separate command that ⌘K does not use.

## The list

One list of at most 12 rows. An icon gives the kind; there are no group headers. The right side says what a row is:

| Row | Right side |
|---|---|
| Session | when it last changed: `Session · 5 min ago`, `Session · closed 2 h ago` |
| Task | `Task`, with its status when it is not to do: `Task · Done` |
| Card | `Card` and the role that has it, or how it ended |
| Wiki page, doc | the kind and the folder |
| Command | its key when that key works on the current screen, else the name of its plugin; While you were away has what is unread there, in the words of its entry ("1 stuck, 5 landed") |

A key you changed in Settings › Shortcuts shows as changed. ⌘N runs New of the plugin whose sidebar has the keys, so only that plugin's New command shows ⌘N, and only then. Two sessions or docs with the same name and the same right side show the exact time or the whole folder; two sessions closed in the same minute stay alike.

**Empty field.** Up to 8 things you opened last, newest first, then commands: four in front, which are the last ones you ran from ⌘K, filled up to four with New terminal, New worktree, New backlog task and Open doc, then the others. The thing on the screen is left out.

**Text.** Case does not matter, Latin and Cyrillic both work, and `ё` equals `е`. A number, with or without `#`, puts the card and the task with this number on top. The order: an exact name, a name that starts with the text, a word that starts with it, the text inside a word, the folder of a page or doc, then commands that only contain the letters in order. Closed and done things go lower, parked ones lower still, except an exact name and your recent things. Among equal matches your recent things come first, then the newest change. While other kinds have a name with a word that starts with the text, one kind takes at most 4 rows (docs 3) and one name at most 3.

**Worktrees.** Open in editor, Open terminal and New session in worktree have a row for each worktree of the workspace and for each folder; the right side names it. The worktree on the screen comes first, then those with an open session in Agents, the folders, and the others that git knows. The text may go on with the name of the worktree or the folder (`open in editor wt`), and a name alone finds its rows too. Until the text has the name, each command keeps at most 8 such rows in their place, and only for the first three groups; the rest stand after every other command.

**Last row.** Search sessions for “text” opens the Agents sidebar with this text in its search field, which also searches messages. It needs the command `agents.search`, so a person who may not read sessions does not have it. Pair iPhone or iPad is always the command of this Mac, also in a window of another computer.

**`>`** at the start keeps only commands.

↩ opens the row on its own screen and moves the keys there; a doc opens in the popup. A card that waits at a gate opens its gate page. ↩ pressed before the first rows show opens the first row when it comes; a letter or an arrow cancels that.

The rules are in ClubmateKit: `PaletteRank` (order), `PaletteModel` (rows, selection), `PaletteSide` (right side), `PaletteFit` (a long name keeps the part that matches).

## Names

Each plugin gives the names of its things in one command, hidden and only for the app: `agents.names`, `backlog.names`, `factory.names`, `wiki.names`, `docs.names`. All reply `{items: [contract.Name]}`:

| Field | Meaning |
|---|---|
| `activity` | the activity id, which also gives the kind |
| `open` | the activity that ↩ opens, when it is another one (a card's gate page) |
| `number`, `title` | what the text is compared with |
| `state` | a word for the right side; the folder for a page or doc |
| `at` | the last change, Unix seconds |
| `ended`, `parked`, `service` | lower in the order; `service` (a gate reviewer, a step session, an agent's own wiki note) goes after equal matches |
| `path` | the file of a page or doc; a doc that is a wiki page shows once, as the page |

`PaletteNames` keeps the last answer of each plugin until the next one; a call that fails or takes over 5 s drops it. It asks when the window connects and again at each opening, one call per plugin at a time, with a limit of 5 s, and decodes off the main thread. An opening draws the last answers at once. Only a plugin that never answered is waited for, at most 100 ms from the start of its call.

**Late rows.** Names that come after the rows are on screen go below them, never above, and never move the selection. With an empty field, rows that no longer exist go away; with a text, they go at the next letter. An answer is always compared with the current text.

**A plugin that is off, fails or hangs** gives no rows and stops nothing else. After a failure it is not waited for again until it answers once.

## Recent things

`RecentThings` holds the last 30 things **you** opened in this workspace on this Mac: a session, task, card, wiki page or doc. The rules:

- A thing is recorded when it comes on the screen by your own action (a click, ↩, a key, ⌘K, a button inside a page), and again when you leave it.
- What an agent, a cron job, a trigger or the phone opens is not recorded.
- A step with j, k or the arrows in a sidebar records nothing. The row where you stop is recorded when you go on to another thing.
- A doc is recorded from the event `docs.shown` and only within 2 s of your own action.
- A session that continues in a new one after a handoff keeps its place.
- A deleted thing goes away. A thing of a plugin that is off is hidden and comes back with the plugin; the 8 rows are counted without it.

The list is in the workspace's UI state on this Mac (keys `recents` and `recentCommands`), so it survives a restart of the app and of the core. It is written only when it changes, each key on its own.

## Limits

- Every plugin sends all its names each time: about 0.5 MB for 2900 sessions. `docs.names` is the slowest, because it lists the files of the workspace; a doc made a second ago can come late.
- The numbers are in [UI latency](ui-latency.md#22-dec-2026-the-command-palette).
