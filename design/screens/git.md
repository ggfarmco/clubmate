# Git and reviews, Mac

Source: `plugins/editors/internal/reviews/sheet_view.go`; `plugins/git/` (`main.go`, `branches.go`, `worktrees.go`, `kept.go`, `offer.go`, `plugin.json`); `plugins/agents/rowmarks.go`; `client/Clubmate/Windows/Workspace/Screens/SectionCommand.swift`; `client/ClubmateKit/Sources/ClubmateKit/Worktrees.swift`.

‹…› is a value. A review is shown by the program for reviews: nvim in its terminal ([terminals](terminals.md)) with the panel of the diffview fork, or a command in a Clubmate terminal. The iPhone and the iPad have none of this, and a Mac window has none for a workspace of another computer. Keys inside nvim are in `docs/shortcuts.md` § Review keys in Neovim.

## Send a review

| Today | Place |
|---|---|
| Opens with "Send" or `gS` in the review's panel in nvim, or with ⌘↩ while its terminal is in front and a comment is open. It is the sheet `editors.review {review, level}`; Esc closes only it | sheet |
| "Send review to ‹agent›?", "To the session that made these changes:", choice of the session | sheet |
| The comments; "Anything else for ‹agent›? (optional)" | sheet |
| "Resolved comments stay as notes and aren't sent.", and a line about files that change again | sheet |
| "Cancel", "Send ‹n› comments" (⌘↩). When disconnected, the sheet explains why Send is disabled. The note stays editable and Cancel works. Reconnecting enables explicit submission without sending the draft | sheet |
| Review of a card: "Send the review to ‹card›?", choice of the step (⌥1 to ⌥9) | sheet |
| "Cancel", "Post to thread" (⌥↩; ⌘↩ when there is no step), "Send back with ‹n› comments" (⌘↩); "Posting keeps ‹card› at ‹step› and notifies no agent." | sheet |
| "Earlier steps" in the choice of the step shows more of them, one level at a time | sheet |
| Error in red: "The comments changed. Read them again, then send.", or the reason of the receiver | sheet |
| A comment: "‹type› · ‹file›:‹line›", "old version" for a line of the old side; for a card they are in groups by view | sheet |
| **The review ended**: "it is no longer there" | sheet |

## Git: where it is

| Today | Place |
|---|---|
| git has no screen. All its actions are in menus, the palette and Settings › Folders | – |
| Menu of a worktree or folder: "Open in editor", "Open terminal", "Terminals" (when one lives), "New session in worktree" | right click on the group in Agents |
| Same menu, own folder of a repo: "Switch branch", "New worktree", only for the owner at this Mac | right click |
| Same menu, repo: "Clean up worktrees"; a folder that is not a repo: "Add repos" | right click |
| Same menu: "Remove from ‹workspace›", "Manage folders", "Reveal in Finder", only for the owner at this Mac | right click |
| "Switch branch", "New worktree", "Remove worktree" (only when a second worktree exists), "Clean up worktrees", "Add repos" | palette |
| Result of an operation that runs in the background | banner or note |

## Git: switch branch

| Today | Place |
|---|---|
| "Switch branch", or "Switch ‹folder› to branch": search, latest branches first, at most 200 rows, "remote" on the ones that exist only there; "‹folder› ▸ ‹branch›" with several folders | picker |
| "Loading", "No matches" | picker |
| Branches that another worktree has are not in the list. When one got a worktree while the list was open: the Mac opens that worktree in the editor; no `git switch` runs | – |
| Another branch: `git switch` in the worktree of the terminal or session on the screen; on a page without one, in the worktree that the window showed last | – |
| **Unsaved files in an editor**: "Save or discard unsaved changes first: ‹names›"; "Clubmate couldn’t check for unsaved changes. The branch was not switched." for an editor that does not say. A file counts anywhere in the checkout | banner |
| **A new folder that you did not look at yet**: refused, with a text that points to "Seen" on the note | banner |
| Commits that no branch holds: "you are leaving ‹n› commits behind…" | note |

## Git: new worktree

| Today | Place |
|---|---|
| "New Worktree in", choice of the folder, "Continue"; only with several folders | dialog |
| "New Worktree", a name, "Create"; it is made in `.worktrees/‹name›` and opens in the editor, when the user is still at the same place | dialog |
| **Wrong name**: "'‹name›' is not a valid worktree name"; **taken**: ".worktrees/‹name› already exists" | banner |
| **origin did not answer**: "Started from the local ‹branch›: couldn't update it from origin: ‹reason›" | note |
| "New session in worktree": "worktree or branch" field, worktrees, "Branches without a worktree", "New branch" / `New branch "‹text›"`; ↩ start, ⌘↩ new branch, ⇥ agent, ⎋ close | sidebar of Agents |
| Its agent view: "Filter agents", "Use ‹agent›"; ↩ pick, ⌘↩ pick and start, ⎋ back | sidebar of Agents |

## Git: remove and clean up

| Today | Place |
|---|---|
| "Remove Worktree", choice of the worktree, "Continue" | dialog |
| "Remove worktree ‹name›? Its branch is kept." or "Remove detached worktree ‹commit›?", "Remove" | dialog |
| What is lost: "Terminals still in it: ‹names›", "Deletes ignored ‹files›.", "Loses ‹n› commits on no branch." | dialog |
| Second question, with unsaved files: "Remove worktree ‹name›?", "You’ll lose changes to this file." or "… these ‹n› files.", the files in a list that scrolls, "Discard and remove"; when an editor does not say: "Clubmate couldn’t check for unsaved changes. You may lose changes.", "Remove" | dialog |
| **Refused**: "cannot remove the main checkout", "worktree has uncommitted changes", "it is locked", "cannot remove the checkout of the workspace folder" | banner |
| **Worktree deleted outside Clubmate**: "Worktree ‹name› no longer exists — back on main" | note |
| Clean up: "Grouped by what removing them costs. Live worktrees and any open in an editor are never listed."; "Filter by folder, branch or task", "all folders", a check box on each | sheet |
| Its button: "Nothing ticked", "Remove ‹n›", "Remove ‹n› · lose ‹what›" (⌘↩); "Cancel" / "Close"; "Show ‹n› more · ‹m› left" | sheet |
| Its progress: "Reading ‹n› of ‹m›…", "Removing ‹n› of ‹m›…", "Cleaned up ‹what›", "‹n› stayed" | sheet |
| **Nothing to clean up**: "Nothing to clean up: no merged, idle or hand-made worktree is left." | sheet |

## Folders of a workspace

| Today | Place |
|---|---|
| "Add repos from ‹folder›": "Filter ‹folder›", "Repos · ‹n›", "Add ‹n› to ‹workspace›", "Cancel" | sheet |
| "Looking for repos in ‹folder›", "Adding ‹n› of ‹m›…"; **none**: "No repos left to add: …"; **slow disk**: "Stopped looking after a few seconds: …" | sheet |
| "Remove ‹folder› from ‹workspace›?", "The folder and its files stay at ‹path›" | sheet |
| What it touches: "Sessions", "Worktrees", "Graphs", "Worktree hooks", "Agent instructions", "Kept", "Cron jobs", "Untouched"; "Also remove the worktrees" | sheet |
| "Remove from ‹workspace›" or "Remove · lose ‹what›"; "Removing"; "Cancel" / "Close" | sheet |
| **Refused**: "A workspace keeps at least one folder.", "Refused while a session runs or waits in the folder." | sheet |

## Where the state lives

| State | Where |
|---|---|
| Worktree on the screen | Mac: `Place` of the workspace in the storage of the app, one root for each folder; each command sends it.  |
| Send sheet of a review: the choice of the session or the step, the note | each window: the screen `editors.review {review, level}`; a press names what it was drawn from, so a second window cannot send twice |
| Reviews: worktree, sides, opener, recipient; which were sent | server: storage of the plugin editors; comments and marks in `review.db` |
| Kept worktrees after a landing | git storage `kept/<workspace>/<path>`; removed when no client looks at the workspace, and that also closes the terminals that Clubmate opened for an nvim there (`plugins/git/kept.go:31`) |
| One git operation at a time for each workspace | memory of the git plugin |
| "Reveal in Finder" | runs on the computer of the core (`plugins/agents/rowmarks.go:207`) |

On the Mac only, in memory: the list of worktrees, the text in a picker.
