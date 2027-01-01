# Wiki, Mac, iPhone and iPad

Source: `plugins/wiki/{screens,view,ui,margin,marks,read,search}.go`; `plugins/internal/cardcall/open.go`; `client/Clubmate/Windows/Workspace/Screens/{SectionScreens,SectionCommand,ListDressing,ScreenView}.swift`, `client/Clubmate/SDUI/ScreenPane.swift`; `client/Companion/SDUI/` (`WikiPage.swift`, `SidebarList.swift`, `PageHeader.swift`, `Collections.swift`, `Content.swift`, `Inputs.swift`, `ScreenPage.swift`, `ChatPanel.swift`); `client/CompanionKit/Sources/CompanionKit/WorkspaceUI.swift`; `client/Clubmate/Windows/PageHeader.swift`; `client/ClubmateDocument` (the web view that all devices share); `docs/shortcuts.md`.

The main iPhone and iPad rows were also looked at in the simulator. `‹…›` is a value.

| Today | Place | Device |
|---|---|---|
| **Tree: head** | | |
| Screen title and the button **New page** (+) | list header | all; ⌘N on the Mac only |
| In a workspace of another computer: no +; ⌘N says "New pages work only in a workspace of this Mac" | list header | Mac |
| No +: a new page opens in the editor of the computer | list header | iPhone, iPad |
| "‹N› pages" (agent notes are not counted): sent to the phone, not drawn there | head of the tree | none |
| Search field, placeholder "Search wiki", searches as you type | top of the tree | all; system search field on iPhone and iPad, ⇧⌘F puts the keys in it there |
| **Tree: groups and folds** | | |
| **New to you**: at most 5 pages that someone else changed after you last opened them. No agent notes, reports or your own changes. Hidden when empty. Only the owner of the computer has it | first section | all |
| New to you row: accent dot, title, "‹who› · ‹15:04 or Jan 2›" | section | Mac, iPhone; iPad draws the title only |
| **Pages**: label over the root pages, only while New to you shows | section | all |
| One group for each project (`book.closed` icon), it folds. Only with two or more projects | tree | all |
| One project: root pages, then folders | tree | all |
| Folder row: folds; shows its page count when folded | tree | all |
| Folder with `index.md` (else `README.md`): takes the title, icon and badge of that page, and a tap opens the page. A top-level folder of a one-project wiki keeps its own name and lists the page first | tree | all |
| Folder that holds only its index page: shown as a page row | tree | all |
| **Agent notes** (`.agents`): folded at first, opens by itself when the open page is in it | last group | all |
| Section header "‹label› · ‹count›" with a chevron | section | iPhone, iPad |
| **Tree: page row** | | |
| Title | row | all; 2 lines on iPhone, 1 line on iPad |
| Icon by kind: page, HTML artifact, mermaid diagram, folder index | row | all |
| Badge "stale" | row | Mac; iPhone (in the second line); not iPad |
| Time of the last change | row | Mac only |
| Selected row | row | all |
| **Tree: row menu** (right click or M on the Mac, long press on iPhone and iPad) | | |
| "Copy path": copies on the device itself; not for a guest | row menu | all |
| "Reveal in Finder" | row menu | Mac |
| "Delete", with the question "Delete this page? It stays in the wiki's git history."; off on a report page | row menu | all; the phone alert has "Delete" and "Cancel" |
| Swipe left: Copy path | row | iPhone, iPad |
| ↩ opens the page and moves the keys to it; on a folder with a page it also unfolds; h l and ← → fold; ⌘3 opens Wiki; ⌃⌘S hides the list | keys | Mac |
| **Search results** | | |
| While there is text, the tree shows only hits, in **Pages** and **Agent notes**, each with a count | tree | all |
| Hit row: title, icon, a piece of the text that starts at the match | row | Mac, iPhone; iPad draws the title only |
| Every word must match; title counts more than heading, heading more than text; at most 50 hits for each project; agent notes are searched also when folded | search | all |
| **No hits**: "No match for “‹query›”" | tree | all |
| An opened hit has all matches marked, and the page moves to the first. The marks stay until the search is cleared or another page opens. Markdown text only, not the margin or a diagram | page | all |
| **Page header** | | |
| Page title | header | all; large title on iPhone, title column in the page on iPad (the bar title appears after a short scroll) |
| Title menu: Copy path, Reveal in Finder, Delete ("Delete ‹path›? It stays in the wiki's git history.") | title | Mac |
| Project name | header | Mac |
| "updated ‹15:04 / Jan 2 15:04› by ‹who›" (an agent session, "you", a person's name, "Former member"); a report: "Updated daily by Clubmate · ‹time›" | header | iPhone (under the title), iPad (title column); on the Mac it is at the top of the page text |
| Badge "stale" | header | all |
| "Edit in ‹editor›": opens the file in the editor on the computer; hidden when no editor is chosen and on a report | header | Mac; key E |
| "History" | header; ••• on iPhone and iPad | all; ⌘Y |
| "Cards", or "Cards · ‹N›" on an HTML or mermaid page; only when the page has cards | header; ••• on iPhone and iPad | all; key C |
| "Copy path" (copies on the device itself), "Delete" (red, asks first; not on a report) | ••• | iPhone, iPad |
| "Show in ‹tab›", when the page was opened from another tab | ••• | iPhone, iPad |
| "Find in Page" | ••• | iPhone, iPad; ⌘F |
| Voice button | bar | iPhone, iPad |
| "Chat" | bar | iPad (⌘B). A panel beside the page in a wide window, else a sheet; "Close Chat" closes it. It stays open when a link opens the next page. Its page chip and its message carry the page that this iPad shows; a chip taken off stays off for that page |
| Chat column | right of the page | Mac (⌘B, ⌘W hides it) |
| Chip "‹page› page" of the open page in the composer; × leaves it out until another page opens or the message is sent; the message carries the page of this window | chat column | Mac |
| **iPad chat with an old Mac app**: "Chat Isn't on This Mac Yet", "Update Clubmate on your Mac to chat here." | chat panel | iPad |
| **Page text** | | |
| Markdown: headings, lists, task boxes (drawn, not pressable), tables that scroll sideways, code with colours, footnotes, local images. The first heading is dropped when it equals the title | body | all |
| HTML page: runs as an artifact | body | all |
| Mermaid diagram: a click opens it over the page, with − + Fit ✕, keys + - 0 Esc, drag, wheel, pinch | body | Mac |
| Mermaid diagram: a tap opens the screen "Diagram" with Zoom Out, Zoom In, "Fit", pinch, double tap; **failed**: "Can't Show the Figure" | body, own page | iPhone, iPad |
| **Broken diagram**: its source and an error box | body | all |
| Link to a wiki page: opens it | body | all |
| Link to another document of the workspace | body | Mac: the doc popup; iPhone, iPad: a doc page |
| Link to a code file: opens in the editor on the computer | body | Mac; on iPhone and iPad an alert: "Open Wiki on ‹computer› to open this file." |
| "card #‹N›": opens the card; web link: the browser; `#heading`: moves there | body | all |
| Link outside the workspace: plain text, or the error "not in workspace" | body | all |
| Linked from, at the end of the text: "Backlog · #‹N›" rows, then "Wiki" and "Agent notes" rows | end of the text | Mac only |
| Select and copy text | body | all; `unverified` on iPhone and iPad |
| Find bar: "Find", "3/12", "No results", Previous match ⇧⌘G, Next match ⌘G, Close Find ⎋ | over the page | Mac (⌘F); iPhone and iPad use the system find bar |
| Pinch zoom, 1 to 4 times | body | iPhone, iPad |
| Long title: the whole title and its caption at the start of the page. They leave with the text, then the bar shows them in one line each. The bar never hides on scroll | top | iPhone, iPad |
| The tab bar shrinks on scroll down | bottom | iPhone, iPad |
| Reading view, the list hides (⌃⌘F) | page | iPad |
| Scroll place of each page is remembered while the app runs | page | Mac |
| Comments, quotes, notes on the text: do not exist on a wiki page | – | none |
| **Margin** (Markdown pages only) | | |
| "In this folder · ‹N›": subfolders first, with age; folder pages only | margin | all |
| "On this page": headings of level 1 to 3, from 2 headings | margin | all |
| "Cards": newest 3 with their state; "All ‹N› cards" from 4 | margin | all |
| "Stale": "‹path› [and ‹N› more paths] changed ‹today 11:02 / Jan 2 15:04›, after this page." | margin | all |
| "Changes": last 3, summary and time; "All ‹N› changes" when there are more | margin | all |
| "Linked from": wiki pages, a lock on agent notes. No backlog tasks here | margin | iPhone, iPad |
| Place of the margin: a column at the right that keeps the outline in view | margin | iPad in a wide window |
| Place of the margin: one folded line over the text, such as "On this page · 4 changes · stale · 2 links" | margin | Mac, iPhone, narrow iPad, iPad in reading view or with chat |
| **History** | | |
| Title "‹page› / History"; "‹N› changes since ‹Jan 2›" or "latest 50 of ‹N› changes" | header | all |
| "Back to page" | header; ••• on iPhone and iPad | all; ⌘Y |
| "Restore this version", asks "Restore ‹path› to this version? The current text stays in the history."; off on the newest change and when the version has no file; not on a report | header; ••• on iPhone and iPad | all |
| "Edit in ‹editor›"; not on a report | header | Mac; key E |
| Changes in groups by day, which fold (count when folded) | list | all; left of the diff on Mac and iPad, over it on iPhone |
| Change row: summary, "‹who› · ‹15:04›", " · current" on the newest | list | all |
| "+‹N› −‹N›" on the change row | list | Mac only |
| Diff: summary, "‹who› · ‹Jan 2 15:04› · +‹a› −‹b›", then each piece under its page heading with line numbers, signs and colours | page | all |
| **No text changes**: "No text changes"; long diff: "‹N› more lines not shown" after 2000 lines; no history: "No changes yet" | page | all |
| **Cards of the page** | | |
| Title "‹page› / Cards"; "‹N› cards"; "Back to page" | header; ••• on iPhone and iPad | all; key C goes back |
| "Edit in ‹editor›" | header | Mac; key E |
| Card row: icon, name, state, a note such as another workspace; off when it cannot open here. A tap opens the card | list | all |
| Row menu "Detach" | row menu | all |
| "Filter cards" from 10 cards; no hit "No match for “‹query›”"; empty "No cards yet" | list | all; ↑ ↓ ↩ and `/` on the Mac |
| **Old phone app**: "this version of the app cannot open a card here: open it in the Factory tab" | alert | iPhone, iPad |
| **New page** | | |
| No form. It writes `untitled.md` (then `untitled-2.md`) with "# Untitled" and opens it in the editor and on the page | + | Mac |
| **States** | | |
| **No pages**: "No wiki pages yet", "Agents write here as they work: how things work, why they were decided, examples. You can add a page too.", button "New page"; the tree says "No pages yet" | page, tree | all |
| **No pages, home workspace**: "Agents write here as they work: plans, lists and notes for your life outside projects." | page | all |
| **No folder in the workspace**: "Add a folder to see its wiki." | page | all |
| **First open**: the last page, else the home page; "No Wiki Pages Yet", "Agents write here as they work. Pages show in the tree." | page | iPad |
| **First open**: the newest page that is not a note or a report | page | Mac |
| **Loading**: spinner; a page that the device has a copy of shows at once, also after a restart. All pages are loaded in advance, newest first | page | iPhone, iPad |
| **Page is gone** | page | Mac: "This page is gone."; iPhone, iPad: "Page Not Found", "It was deleted or moved." After a delete on this device the page closes instead, and on the iPad the next page opens |
| **File cannot be read or is over 4 MB**: the error as text in the page | page | all |
| **Plugin stopped**: "Wiki stopped", the last error and "Restart", over the kept page or in place of it | page | iPhone, iPad |
| **Action failed**: "Couldn't Do That", "OK" | alert | iPhone, iPad |
| **Offline**: a row over the list with "Check connection" ("Pair again" when access was removed); every page can still be read, also one that was never opened | list | iPhone, iPad |
| **Offline, page from its copy**: "Offline · as of ‹time›" under the title | page | iPhone, iPad |
| **Offline, nothing kept**: "Page Not Saved on This iPhone", "Reconnect to ‹Mac› to open ‹page›.", "Try Again"; "Access Revoked" or "Pairing Lost", "Pair Again"; "Connecting to ‹Mac›…" | page | iPhone, iPad |
| **Core slow or cut**: the tree and the pages of the copy on this Mac, also after a restart of the app; a page that this Mac never opened shows the spinner | tree, page | Mac |
| **Plugin stopped or crashed**: "Wiki crashed, restarting" or "Wiki stopped" with "Restart" above the last copy; the pages that this Mac has can still be opened | tree, page | Mac |
| **The plugin refuses the page**: "Can't load this page", the reason and "Try again", in place of the page or as a line above its copy | tree, page | Mac |
| **No wiki plugin on the computer**: the tab is hidden | tab bar | iPhone, iPad |
| Unread badge on the Wiki tab: none; the only unread mark is New to you | tab bar | none |

## Where the view state lives

The server keeps no open page. The tree, the page, History and Cards name their object in the route (`wiki.list`, `wiki.page`, `wiki.history`, `wiki.cards`), and each action sends its page.

| State | Where |
|---|---|
| Open page, History, Cards, picked change | Mac: `Place` of the workspace in the storage of the app, so it is there after a restart |
| Search text | Mac: the route of the tree |
| Marks of the opened hit | Mac: `find` in the route of the page; gone when the search is cleared |
| Folds | Mac: the tree; memory of the app |
| Page of the chat chip | Mac: `Place`; × removes it, a sent message brings it back |
| When each page was last opened | server, wiki storage `read/<workspace>` (`since`, `opened`), read by New to you. A page opened on one device leaves the section on all |

On the iPhone and the iPad each device has its own: the open page and its Back list, search text, folds, the picked change of History, the copies of the pages (at most 64 MB for a workspace, with the open tasks), and the removed page chip of the chat.

- `.pages.json` in the wiki folder (title, sources, writer, report) and git history are data of the wiki, not view state.
- An iPhone or an iPad with a store build has the old pages through the adapter of the core.

## Does nothing or is missing on the phone

- The phone cannot edit a page, make one or show it in Finder.
- Restore, Back to page, History and Cards are inside •••. The system Back from History or Cards leaves the whole page.
- Find in Page is missing in History and Cards.
- "+‹N› −‹N›" on a change row, the time on a page row and the page count are missing. On the iPad also the stale badge, the hit text and "who · time" in the tree.
- Backlog tasks in Linked from are missing.
- The hints ⌘Y and C show in the margin, also on an iPhone with no keyboard.
- ⌘N does nothing on Wiki.
- Chat is missing on the iPhone.
- Scroll place is not kept.

On Mac, open a page and press ⌘B. If the page has no chosen chat, the session picker takes focus. Dismiss the first-use hint and press J to move in the picker.

A person who may not start agents has no New page, Edit, Delete and Restore. A guest has no Edit in editor, Copy path and Reveal in Finder.
