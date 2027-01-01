# Words that open the editor, all screens

Source: `plugins/internal/editorapi/state.go` (all labels and messages), `plugins/agents/` (`transcript_view.go`, `offer.go`, `rowmarks.go`, `repos_view.go`, `askdoc_view.go`, `away_view.go`, `decide_view.go`, `graphs/view.go`, `graphs/stepview.go`), `plugins/{factory/view_review,hooks/view,wiki/view,git/offer}.go`; `client/ClubmateKit/Sources/ClubmateKit/` (`Shortcuts`, `AgentsKeys`, `CommandPalette`).

A label names no program. Its tooltip names the program and the key: "Open in Neovim gf". The words come from the server, so an old stored card is drawn with them too. The program has its name only where the user picks it (Settings › Code and terminal, the offer to change it), in a message that it is missing, and in the title of its terminal.

## Mac

| Today | Place |
|---|---|
| "Open in editor" (gf) | tool card that read or edited a file, Hooks, code excerpt in an ask doc, row of a repo in a task across repos, menu of a worktree or folder in Agents, ⌘K for each worktree |
| "Open output in editor", "Full output in editor", "Open ‹step› output in editor" | tool card with a long or cut output; graph run, step |
| "Edit in editor" (E) | Wiki page, history, cards |
| "Full diff" | edit card |
| "Open review" (⌘R), "Review ‹n›/‹m› · ‹k› comments" | session header, review card |
| "Review" | landing card |
| "Review changes" (R) | decision page; on a Factory card the button is "Review" |
| "Open review tool", never the main button: the program gets the worktree and not the changes (lazygit) | in place of each review button |
| Offer of a file, places, a review: "Open ‹file›", "Show ‹title›", "Open the review of ‹branch›"; buttons "Open in editor", "Show in editor", "Open review"; used: "Opened ‹file› · ‹time›" | transcript |
| Offer of a worktree: "Open ‹branch›", "another worktree" or "a new worktree", "Open in editor" | transcript |
| Offer to change the program: "Open files in ‹name›", "Use ‹name›", "Instead of ‹now›." The whole command is shown, wrapped, never cut | transcript |
| **Offer that cannot run**: "No editor is chosen.", "‹name› was not found.", no button | transcript |
| After g: "g → f file in editor · g first · …" | status bar, Agents |
| "Session and Editor" (⌘J); **none**: "No editor open yet" | View menu; note in the status bar |
| "No command chosen": no button, no key, no hint | everywhere |

## Messages

| Today | Place |
|---|---|
| "Neovim was not found. Install it or choose another editor in Settings › Code and terminal." | after a press |
| "Clubmate needs Neovim 0.10 or newer." | after a press |
| "Neovim did not answer. Check its terminal for a prompt." The terminal comes to the front | after a press |

## iPhone and iPad

None of these buttons is there: the server takes each action with `needs: ["local"]` away by its id, not by its text. An offer is one quiet line, "Offered on the Mac" and what was offered. "Review changes" opens the page of changes on the device.
