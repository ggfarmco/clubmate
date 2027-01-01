# Review of changes

Source: `plugins/editors/internal/reviews/` (the record, counts, offers, the Send sheet), `internal/nrev/` (comments, marks, the list of files), and for what Neovim draws the fork `diffview.nvim` (`lua/diffview/review/`, `lua/diffview/scene/`, `lua/nrev/`) with `nvim/fork.lua` and `nvim/client.lua`. The behaviour is in `docs/nvim-integration.md` § Review changes, the keys in `docs/shortcuts.md` § Review keys in Neovim.

‹…› is a value. Read from the code and the docs, not looked at in the app. Today the review is drawn only by Neovim in a Clubmate terminal, or by a command that the user chose, which has none of the rows below. The iPhone and the iPad have no review; `factory.changes` shows the lines of a card's diff there.

## Ways in

| Today | Place |
|---|---|
| "Full diff": the worktree against the checkpoint before the turn, with the session as opener | edit card in a session |
| "Open review" (⌘R), "Review ‹n›/‹m› · ‹k› comments"; "Close reviews" in the session's menu asks first | session header, menu |
| Offer of an agent: "Open the review of ‹branch›", "‹n› files · ‹t› test files · ‹k› comments", "Open review" | transcript |
| "Review changes" (R): the whole card, each landed part, what came after the parts | Factory card, gate, decision page |
| "Review" on a landing | landing card |
| No review program chosen: none of these buttons | everywhere |

## Header of the panel

| Today | Place |
|---|---|
| "Review" and who made the changes ("Claude · ‹session title›"), or the title of the card's review and up to some lines about it | top |
| "base" and "changes": "Before turn ‹n› · ‹sha›" or "‹branch›"; "‹branch› · working tree", "(detached ‹sha›) · working tree" or a commit | top |
| Progress bar, "‹n› / ‹m› reviewed" | top |
| "+‹a› −‹d›", "‹k› open comments" or "no comments" | top |
| "Show" code, tests ‹n›, generated ‹n›, reviewed: checkboxes. Tests and generated files are hidden at first. The progress counts what shows | top |
| **All reviewed**: "✓ All ‹n› files reviewed · ‹k› comments for ‹recipient›" | top |
| **After Send**: "✓ ‹n›/‹n› · ‹k› comments sent" | top |

## List of files

| Today | Place |
|---|---|
| One folder for each parent directory, or nested folders (t); folders fold | panel, the only part that scrolls |
| File: kind of change, name, +/− lines, number of open comments | row |
| ○ to review, ✓ reviewed, ● changed since you marked it | row |
| Mark as reviewed (r); the mark belongs to the content, so it stays over new turns while the file is the same | row |
| Next and previous file to review (]f [f), next and previous file (⇥ ⇧⇥), first and last | keys |
| Stage, unstage, restore to the left side (s, S, U, X) | keys |
| The list changes by itself when the agent writes files; the mark, the open file and the cursor stay | list |
| Copy all comments | foot |
| "Comments · ‹k› open": the first ones with file, line and first words, "+ ‹n› more"; a click goes to the comment | foot |
| "Send ‹k› comments" (⌘↩), the primary button once all is reviewed; "‹k› here · ‹n› in other reviews of ‹card›" | foot |

## Diff

| Today | Place |
|---|---|
| Two panes, old at the left and new at the right; one pane in a narrow part, removed lines above the added ones | middle |
| Above each pane: label, tag ("checkpoint ‹sha›", "merge-base ‹sha›", "editable", "read-only"), path | pane header |
| Changed words inside a line are stronger, in two panes only | line |
| Unchanged lines are folded, in two panes only | pane |
| **New file**: one pane, "new file · ‹n› lines" | pane |
| **Deleted file**: old text, and "Deleted in ‹right side›" | pane |
| The right side can be edited when it is the working tree, with the user's own language server | pane |
| Open the file in the editor (gf) | key |
| Next and previous change, next and previous comment | keys |
| A change of the agent redraws the open file; the place stays | pane |

## Comments

| Today | Place |
|---|---|
| Comment on one line or on a selection, on the old or the new side; straight to its text, no kind to pick | line |
| Open comment: an amber band under its line, from the indent of the code; one tone for every kind | under the line |
| Thread: "↳ agent · ‹text›", "↳ you · ‹text›"; what the agent did is "↳ ‹text›" | band |
| Reply, resolve or reopen, delete | the comment under the cursor |
| **Resolved**: one faint line with its first words. **Sent**: "sent to ‹name›" | under the line |
| **The line changed since**: broken edge, "⚠ code changed" | band |
| A reply to a resolved comment opens it again | band |

## Send sheet

| Today | Place |
|---|---|
| "Send review to Claude?", "To the session that made these changes:" or "To", a list of sessions of the worktree and "New session in ‹worktree›" | sheet |
| The comments with file and line | sheet, scrolls |
| "Anything else for Claude? (optional)" | field |
| "Resolved comments stay as notes and aren't sent. Files Claude changes again turn ● here." | text |
| "Send ‹k› comments" (⌘↩), "Cancel" | buttons |
| From a card: "Send the review to ‹card›?", the steps the card can go back to, "Send back with ‹k› comments" (⌘↩), "Post to thread" (⌥↩), "Cancel" | sheet |
| **Nothing open**: "No open comments to send" | sheet |
| **The last send is unknown**: "Can't tell if the last send reached ‹card›. Try again in a moment." | sheet |
