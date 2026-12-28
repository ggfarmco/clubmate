# Agents workspace sheets

Source: `plugins/agents/folder_sheet.go`, `archive_sheet.go`, `cleanup_sheet.go`, `repos_sheet.go`.

| Today | Place |
|---|---|
| Remove folder, blocking sessions and tasks, worktrees to remove, files and commits at risk, cron, graphs, hooks, instructions, kept data | Folder impact |
| Archive task, sessions, repositories, remove anyway, branch after removal, jobs to pause, folders, close only, blockers | Archive impact |
| Filter worktrees, expand groups, more, select a group or a row, inspect local changes and jobs, remove selected | Cleanup |
| Scan folder, filter, already added, choose repositories, add, decline the offer | Add repositories |
| Cancel, confirm totals, progress, failure, stale plan, items kept | Sheet footer and result |
| Each device keeps its choices until it submits them with the version it saw | All four sheets |

Cleanup selects a merged, clean worktree only if no session will close and no work is at risk. The user must select other eligible rows individually. Archive, Cleanup and Remove folder check the paths and contents of local changes again on submit. If they changed, review the updated sheet before confirming.

A paired device can detach a folder and keep its worktrees. Removing worktrees from that sheet, Cleanup and Add repositories require the local Mac. Archive on a paired device cannot discard work or remove a folder.

On Mac, Clean up worktrees and Remove folder open the sheet for the specified root. Add repos opens the sheet for the requested folder. Confirm sends the displayed revision and an explicit list of checked paths. Close only sends empty path and folder lists. Cancel discards the selection without applying it.
