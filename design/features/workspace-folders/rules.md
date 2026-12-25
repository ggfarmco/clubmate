# Workspace folders

The user, 9 Dec 2026: «У нас пропала важная фича что мы теперь не видим какие проекты подключены к воркспейсу». The Mac shell (6 Dec) took away the title pill, the only full list of folders. Claude Design rounds 1 and 2, 9 and 10 Dec 2026, canvas "Clubmate · workspace folders".

Boards: `R2-D-Dock-icon.dc.html`, `R2-Room-States.dc.html`. Rejected: A (a folder level in the tree), B (folders in the workspace grid), C (a docked Folders row) and the comparison of C and D, in `rounds/`.

## Ruling (the user, 25 Dec 2026)

«Я бы убрал эту иконку и сделал все через экран настроек». The dock icon, its marks and its popover are gone. The list is the Folders page of the workspace in Settings; ⌘K "Folders of ‹workspace›", the text of the new-folder note and Manage folders open it. The rules below on Icon, Marks, Room, the popover and its place are history; Menu, Seen, Group label and "Nothing is current" hold.

## Ruling (the user, 10 Dec 2026)

| Decision | The user's words |
|---|---|
| A small icon beside the workspace name in the footer; a click opens the list. No names at rest | «рядом с воркспейсом маленькую иконку которая бы показывала и по ней можно было бы кликнуть» |
| The glyph alone, no count | «Только иконка» |
| No folder list and no Folders row on the iPhone and the iPad, though the boards propose one | «я вообще сомневаюсь что это надо на iphone/ipad» |

The group label is the plugin's, so the iPhone and the iPad show the same `shop · main`.

## Rules

- **Icon:** between the switcher's ⌄ and the first plugin slot. A 22 pt chip, 1 pt `borderStrong`, radius s, `text2` ink; 28 pt with its margins. The pointer lights only the chip (`hover`); `pressed` while the list is open. It shows with 1 folder too. Not in Home.
- **Marks:** a hollow ring = a folder that is not Seen; an amber dot = a folder gone from the disk; amber wins.
- **Room:** the fixed part of the dock is 28 pt wider; else the dock name rules of `design/features/shell/rules.md` hold: slots go into More first, down to 2, then the name is cut.
- **List:** a 320 pt popover above the icon. "storefront · 4 folders"; a row per folder in the workspace's order with its count of open top-level sessions; "· new"; a "missing" badge; the folders inside a folder that is not a repo are one step in and the parent shows the sum; "Add a folder to ‹workspace›…" last. 12 rows, then a scroll.
- **Nothing is current:** no row is selected and a click switches nothing. ↩ or a click puts the tree cursor on the folder's first group in Agents; a folder with no session opens its menu.
- **Menu:** m or a right click, the menu of the folder's own row. A missing folder has only Remove from ‹workspace›…
- **Seen:** only Seen in the status line clears "new". A click on the note's text opens the list.
- **⌘K** "Folders of ‹workspace›" opens the same list above the icon, also with the sidebar hidden: the dock is always on screen (21 Dec 2026, `design/features/dock-hidden/rules.md`). No key of its own.
- **Group label:** `shop · main` with 2 or more folders, the branch alone with 1.

## Where the app differs from the boards

- The folder's path and "added by ‹session›" are in the row's tooltip, not in a menu header: a system menu has no such header here.
- Switch branch… is not dim before Seen; git refuses it with the reason, as from the group row.
- A missing folder has the glyph with a question mark, not a dashed one (no such system symbol).
- ⌘K does not have a section per folder; the folder actions stay as they are there. ⌥⌘F is not bound.
