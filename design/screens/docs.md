# Docs, Mac, iPhone and iPad

Source: `plugins/docs/view.go`, `screens.go`, `live.go`; `pkg/docrender`, `pkg/docext`; `client/Clubmate` (`PopupPanel.swift`, `App/PopupWindow.swift`, `App/ClientHost.swift`, `SDUI/ScreenPane.swift`, `App/WorkspaceSession.swift`, `App/ClubmateApp.swift`); `client/Companion/SDUI/ScreenPage.swift`; `client/Companion/Plugins/Agents/SessionDetailView.swift`; `client/CompanionKit/Sources/CompanionKit/Docs.swift`, `TabNavigation.swift`; `client/ClubmateDocument`; for the threads also `SDUI/DocumentReview*.swift` and `ClubmateDocument/Web/review*.js`; `docs/shortcuts.md`.

The Mac rows were looked at in the app, apart from cards and web links; the iPhone and iPad rows are read from the code. `‹…›` is a value. Ask docs (questions, comments, options) are a separate page of the agents plugin. They share the web view and are not in this list.

| Today | Place | Device |
|---|---|---|
| **Where a doc is opened** | | |
| There is no Docs section, no dock icon and no docs screen | – | all |
| "Open Doc" (⇧⌘D): list with search over all docs of the workspace, docs by agents first, icon by kind, ↩ opens | menu, ⌘K | Mac |
| Docs by name in ⌘K | ⌘K | Mac |
| Materials groups waiting offers and questions under Needs you, answers under Decisions and other files under Documents. Empty sections disappear. | header popover with a waiting count | Mac |
| Materials: see `materials.md` | header button, sheet in compact width and popover in regular width | iPhone, iPad |
| A turn with no reply text shows its document cards in a separate row. Releasing a held offer puts it on the original turn. | transcript | all |
| Doc card "Open ‹title›", folded "‹N› docs mentioned", doc links | transcript | all; the exact words are confirmed for iPhone and iPad only |
| Select a session with an unread offer. The card waits for Open. A Done gate can delay the card until release. | transcript | all |
| Open a file from the card or Materials. The waiting mark clears across the workspace. Other devices keep their pages. Reopen the same card there. | popup on Mac, page on iPhone and iPad | all |
| Links in wiki pages and tasks; documents of a Factory card | those pages | all |
| nvim: `,mp` or `:ClubmateDocOpen`; "Not a Markdown, mermaid or HTML file" | editor | Mac |
| **Frame** | | |
| Panel over the dimmed window, 80% of it. A click outside, Esc or ⌘W closes it | window | Mac |
| Own window ("Pop out", ⇧⌘O), 900 × 760, title is the doc title; closing it closes the doc | window | Mac |
| "Switch Popup Focus" (⇧⌘J): hides and shows the panel; doc, Back list and zoom stay | menu | Mac |
| Page pushed on the current tab | page | iPhone, iPad |
| **Header** | | |
| File name | header | Mac |
| Doc title: first heading, or `<title>` of an artifact, else the file name | bar title | iPhone, iPad (title column in the page on iPad; not on an artifact) |
| "File · ‹file name›", with no folder | under the title | iPhone, iPad |
| "Back", only after a link opened a second doc | header | Mac; iPhone and iPad use the system Back |
| Zoom level, such as "125%", only when it is not 100%; a click or ⌘0 resets it | header | Mac |
| "Find" | header; bar on iPhone and iPad | all; ⌘F |
| "Pop out", "Close" | header | Mac |
| "‹N› threads" with a dot for a new answer, or "‹N› needs you · Check edit" when a change waits for a look, and arrows to the thread before and after in reading order; only on a document that takes questions. At "0 threads" the arrows are off | header | Mac |
| List of threads, 402 wide: "All threads", "Open", "Resolved" with their number; a row has the first words of the question, the number of messages, the state, the passage and "Place changed"; "Check edit" and the state of a change stand in the place of the state; "Private note" for a thread with a note that is not sent; "Draft" for a question whose place is gone. Empty: "No threads yet", "Select a passage to start a conversation." | popover of the count | Mac |
| End of the list: "Send ‹N› notes" and under it "To ‹session› · ‹N› pictures", or the reason why they cannot go (the button is off then); "Mark reviewed", or "Reviewed" when nothing changed since. Notes on their way: "‹N› notes · ‹state›" with "Cancel" or "Open session". A refusal stands under the buttons | popover of the count | Mac |
| Voice button | bar | iPhone, iPad |
| "Show in ‹tab›" when there is one; "Find in Page" when a back chip shows | ••• | iPhone, iPad |
| "Ask a person" (when the workspace lets you ask one; not on a document that takes questions and has a known author, where "@" does it), first: the form with the document and the selected text | menu of the selection; right-click on the Mac, ••• on iPhone and iPad with no selection | all |
| The document of a question: title, "From ‹asker›", "Read only until you answer" ("until they answer" for the one who asked), Find. No ask, no copy of the path, links to other pages are plain text. After the end: "The document is no longer available." | page of its own | all |
| "Copy Path": copies on the phone; not for a guest | ••• | iPhone, iPad |
| **Document** | | |
| Markdown (`.md`, `.markdown`): headings, lists, task boxes (drawn only), tables, code with colours, footnotes | body | all |
| The first heading is dropped when it equals the title | body | iPhone, iPad |
| Mermaid file (`.mmd`) and mermaid blocks | body | all |
| A diagram opens large: − + Fit ✕, keys + - 0 Esc, drag, wheel, pinch | over the doc | Mac |
| A diagram opens the screen "Diagram": Zoom Out, Zoom In, "Fit", pinch, double tap; **failed**: "Can't Show the Figure" | own page | iPhone, iPad; not from an artifact |
| **Broken diagram**: its source and an error box | body | all |
| Artifact (`.html`, `.htm`): runs with its scripts | body | all |
| Local images, up to 2 MB each and 8 MB for one doc; more than that: the image's text and "image too large" | body | all |
| Select and copy text | body | all; `unverified` on iPhone and iPad |
| Outline, history, edit button: do not exist | – | none |
| **Questions under a passage** (`.md` and `.markdown`; not a wiki page, a stored copy or the document of a question; needs the right to prompt agents) | | |
| Bubble at the end of the selected passage, "Ask about this passage". A click or the first letter opens the field. Where a mark stands there, the bubble is to the right of the mark, or under it when the page ends | body | Mac |
| Field: "Ask about this passage…", paperclip, "Save note", "Fix this", "Ask". "Save note" keeps the text for the person alone. "Fix this" asks the author to change the document; it is off with the reason in its tip. After an answer of the author "Fix this" is the main button of an empty reply. Pictures by paste, drop or paperclip stand above the text, each with ×; an error such as "Could not attach trace.png. Image is over 8 MB." stands at its file | under the passage | Mac |
| "@" in the field: list of people (picture, "@‹handle›", name, "Workspace") and the author ("Author"), the first one picked; "No other people in this workspace." under the author when there is nobody. A picked name is tinted | under the text | Mac |
| A person in the text: the button "Ask @dana", "Ask @dana and @sam", "Ask @dana and Claude", "Ask @dana +2" (all names in the tip); no "Fix this"; "They’ll see the passage, thread and all pictures, including old ones." and the box "Include whole document", off | over the buttons | Mac |
| Card: questions and answers, "Reply…", "Resolve". "Resolve", "Reopen", "Stop answer", "Retry" and "Choose session" are quiet text with no border; only the main button is filled. Under a paragraph, a list item, a whole table, a code block or the caption of a diagram. One card is open at a time; its passage is underlined | under the passage | Mac |
| States of an answer: "Asking Claude…", "Answering" with "Stop answer" at the right edge, after two minutes the last activity and the minutes with the button in the same place, "Stopped" or the reason with "Retry" | card | Mac |
| Request for a change: a line with the state ("Queued", "Editing the file…", after two minutes the last activity and the minutes, "The author was stopped", "The request may have been sent", "Same passage changed", "Place changed" and others) or the reason why the author does not start, and "Cancel", "Open session", "Retry", "Send again", "Choose session" (open sessions only). When the author changed the file before the work stopped or failed, "Before" and "After" stand over that line | card, under the message that asks | Mac |
| Two requests for one passage: "Earlier", the text of the other request; "Compare" adds "Yours" and "Now", "Cancel request" drops this one. When the passage changed: "Asked" and "Now" | card | Mac |
| Saved change: "‹N› earlier messages" folds the talk before it; "Saved to file ‹time›", "Before" and "After" with the look of the document, "Removed", "‹N› other places changed"; whole items of a list keep their bullet, number and level, a part of an item and a row of a table show their source text; "Undo change", "Reply", "Looks good". When somebody changed the passage later: "Now" and the reason why nothing was undone. After "Undo change": "The change was undone". An answer with no change: "The file did not change", or "This passage did not change · ‹N› other places changed" | card | Mac |
| Long answer: six lines and "Show ‹N› more lines", "Show less" | card | Mac |
| Pictures of a question and of an answer as tiles; a click opens the viewer of the chat; "Image not loaded", "Image not found" | card | Mac |
| "Thread menu": "Open session", "Delete thread" (asks first) | ••• of the first message | Mac |
| Resolved: history, "Resolved", "Reopen", no field | card | Mac |
| People who were asked: "Waiting for @sam · 2 days" or that the person reads, "Take back" (quiet text, as "Resolve") for each; after that "Question to @sam taken back" or "@dana left the workspace" with "Access ended" | card, over the field | Mac |
| People in the list and in the margin: "Waiting for 2 people", "@dana replied", with the dot of an unread answer; never amber | popover of the count, margin | Mac |
| **The page of a person who was asked** (no right to see the work needed): title, "From ‹name›", Find, Pop out, Close. No list, no arrows, no note, no "Fix this", no "Resolve", no menu | header | Mac |
| The passage alone, or the copy of the whole version with plain links; under it the card: messages of "You", "Reviewer", other people and the agent, then "Reply…" with the paperclip, "Later" (while the question waits; quiet text, ⌥⌘L, the tip names the key) and "Send" | body | Mac |
| "@" there: "Only the reviewer can invite people." | under the text | Mac |
| Closed: "Resolved · Read only", no field; "Read only" when the reviewer left the workspace. Access ended: "This conversation is no longer shared with you." | card, body | Mac |
| Saved note: "Only you", "Edit", and on the last one of the card "Send ‹N› notes" with the recipient and the pictures, or the reason and "Choose session". "Edit" opens the field of the note with "Cancel" and "Save"; when another device changed the note meanwhile, its words stand above the field with the reason. A note on its way has the state of the author with "Cancel" or "Open session", then "Sent" | card, under the note | Mac |
| Dot at a block that is not as the person read it, after "Mark reviewed"; text that was removed has its dot at the block beside it. The tip says which | left of the text | Mac |
| Mark: bubble with the number of messages, dot at its corner for a new answer (it takes no width), check when resolved, "Check edit" with a pencil for a change that waits for a look, "Note" for a thread with notes only; "‹N› threads" for threads on one line. It does not move when the card opens | margin, also for a table or a diagram that is narrower than the text, on the line of the cell; right of a wider one. When the page is narrow: the end of the passage, or right of what the table or the diagram shows | Mac |
| **No author**, **no copy possible**: the reason and "Choose session". **Offline**: "Offline · Draft kept on this Mac" | field | Mac |
| **Place gone**: the quote and "Place changed" over the card, also when the same words stand at another place; a row of the list says "Place changed" once, a draft says "Draft" too | card, list | Mac |
| **Links** | | |
| Another doc | body | Mac: same popup, Back returns; iPhone, iPad: a new page |
| Same doc with `#heading`: moves there | body | all |
| Wiki page | body | iPhone, iPad: the Wiki page; Mac: the file in the same popup |
| "card #‹N›" | body | Mac: closes the popup and opens the card; iPhone, iPad: opens the card |
| Code file | body | Mac: opens in the editor; opens Settings › Code and terminal when the chosen editor or command is gone; iPhone, iPad: an alert "Open Docs on ‹computer› to open this file." |
| Web link: the browser; on the Mac not from an artifact | body | all |
| **Stored copy of a Factory document**: "this document is a stored copy: the editor does not open it" | message | Mac |
| **Find and zoom** | | |
| Find bar: "Find", "3/12", "No results", Previous match ⇧⌘G, Next match ⌘G, Close Find ⎋. The text stays over links and Back | over the doc | Mac; iPhone and iPad use the system find bar |
| Zoom 50% to 300% (⌘= ⌘-, trackpad pinch); resets when the popup closes | body | Mac |
| Pinch zoom, also on an artifact | body | iPhone, iPad |
| Long title: the whole title and its caption at the start of the page. They leave with the text, then the bar shows them in one line each. The bar never hides on scroll | top | iPhone, iPad |
| HTML document: the title of the system, large on the iPhone, that folds into the bar | top | iPhone, iPad |
| Text runs under the bar and under the tab bar. The tab bar shrinks on scroll down | page | iPhone, iPad |
| Reading View (⌃⌘F): no bars, no list | page | iPad |
| **Live changes** | | |
| The file changed: the text is replaced and the scroll place stays. An open card, a field with its cursor and the marks stay too. An artifact starts again and loses its state | body | all; the scroll place on iPhone and iPad is `unverified` |
| **The file changed during a review** (an open thread, a draft or a note that is not sent): the text stays, and a line at the top edge says "Updated · ‹N› passages" with "Compare". Compare shows the new text with Before and After under each changed passage; what the person looks at, the selection, the cursor and the draft stay; ✕ "Close comparison" leaves the new text. Without a review, or when the document opens again, the newest text shows at once | over the doc | Mac |
| Card of a change: "Show change" and "Compare" bring the new text with its changes, "Looks good" and a successful "Undo change" bring the new text, "View original" / "Hide original" shows the passage as it was, when the computer has that version | under the passage | Mac |
| **Select new place**: the line says "Select the new passage in the text", "Use selection" (off until text is selected), ✕ "Cancel" | over the doc | Mac |
| **States** | | |
| **File deleted or moved while open**. "File no longer exists" and the file path replace the text. When the file returns to the same path, the page shows its current contents automatically. | body | all |
| **Slow or cut core**: the document that was open last is there at once, also after a restart of the app. Its pictures come when the core answers; until then their text stands there | body | Mac |
| **Plugin stopped or crashed**: a strip at the top edge: "Docs stopped" with the reason and "Restart", or "Docs crashed, restarting" with no button; the document stays, and Find, Pop out and Close move below the strip | over the doc | Mac |
| **Loading**: spinner; a doc that was open before shows at once | page | iPhone, iPad |
| **Failed to open** (too large, not a document, not in the workspace): "Can't Open Document", the reason, "Try Again"; the app also tries again by itself. With a kept copy the doc stays under "Can't Open Document · ‹reason›" | page | iPhone, iPad |
| **Plugin stopped or crashed**: "Docs stopped" with the reason and "Restart" over the doc | page | iPhone, iPad |
| **Failed to open from Open Doc**: a banner with the reason | window | Mac |
| Reasons: "not in workspace", "not a document" (unsupported file), "too large" (over 4 MB), "not found" | message | all |
| **Wiki page that no longer exists**: "Page Not Found" | page | iPhone, iPad |
| A saved document opens at the linked heading even when first saved at another heading or at the start. A plain link opens at the start. All other parameters must match. | links after offline restart | iPhone, iPad |
| Follow a document link offline. A saved target opens in the source workspace. If missing, Try Again retries the connection. Back returns to the source in one step and cancels the wait. | link in a document | iPhone, iPad |
| **Offline**: a doc that was open before shows its copy with "Offline · as of ‹time›" under the title, also after a restart; another one says "Page Not Saved on This iPhone", "Reconnect to ‹computer› to open ‹doc›.", "Try Again", and loads by itself when the computer is back | page | iPhone, iPad |
| Confirmation: only "Delete this thread?" | window | Mac |
| Esc leaves one thing at a time: list, large picture or diagram, find bar, menu, Select new place, field, card, comparison, document | window | Mac |

## Where the view state lives

- The open document and its Back list are the stack `docs` of `Place`, one for each workspace, in the storage of the app on the Mac. They are there after a restart.
- Zoom, the text of Find, and the hidden or popped-out window are in the memory of the app.
- Drafts, questions that are not confirmed, and which thread is open: in the storage of the app on the Mac, for each document and person. Pictures of drafts are files beside it. Folded answers, the filter of the list and the scroll place are in memory.
- Threads, messages, pictures, and what was read: in the agents plugin, for each person.
- The plugin keeps, in memory, only which documents are open on a client (for the file watch), the last 16 docs that phones read, and the version number of each.
- Stored in the plugin: `delta/docs/<workspace>/…`, the counters for `docs.list {since}`.
- ⌘K leaves out the document that is open and lists it again after it closes.

## Does nothing or is missing on the phone

- A list of all docs of the workspace, its search and "Open Doc". Only the docs of one session can be listed.
- Reading a doc offline that this device never opened.
- "From ‹board›", Pop out, zoom level.
- An edit button is missing on all devices.
