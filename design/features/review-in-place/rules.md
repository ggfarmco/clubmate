# Review in place on Mac

Approved on 1 January 2027 for Markdown plans and documents. The design is A1, a bordered conversation under the passage. Build the first version through Factory. Approval covers a new module if necessary. The first check is time to an answer in place.

## Reference page

Run `node design/features/review-in-place/final.mjs` from the repository root. No package install, browser server or network is necessary. It writes three self-contained pages beside the source.

| Page | Contents |
| --- | --- |
| `final.html` | Five comparisons, then the document, pictures, people, full cycle, anchors and long replies. Expand Scope and keys for the change list, the Docs passport, key conflicts, reader and core requirements, and later work. Switch between Dark and Light. |
| `direction-pictures.html` | Dark frames for the image field, delivery, messages and errors. |
| `direction-people.html` | Dark frames for invitations, guest views and access changes. |

The examples use a plan adapted from `docs/ui-latency.md`, invented handles and drawings. The source reads the Mac renderer’s `document.css` and `ask.css`, design fonts and theme roles. The comparison table reads [the Docs passport](../../screens/docs.md). Rebuild at the approval commit for the original baseline. The controls for appearance, screen, fold, pictures and long answers demonstrate the design. Sending, editing and access checks belong to the implementation.

## User rulings, verbatim

All quotations below are from **1 January 2027**. The access note applies to shared review threads. The existing private question form shown under Today keeps its current rule.

### Initial scope and discussion

> сделать наивный встроенный инструмент без nvim внутрь clubmate

> Сначала только Mac

> У меня есть идея что я хочу единый инструмент для
> 1) ревью кода
> 2) ревью документов
> 3) ревью дизайн-документов
>
> хочу чтобы это было интерактивно, то есть я мог спросить вопрос и получить ответ на него прям в моменте, а не целиком отправлять и ждать раунда следующего

> Быстрый feedback-edit cycle

> Подключай астру к обсуждениям тоже

> было бы прикольно чтобы я мог тыкнуть в документе или коде кого-то с кем работают если они со мной в одном воркспейсе

> Я не уверен на счет боковой сессии, может какие-то треды прям на месте? Как в гитхабе?

### Round 1

> Да, так
>
> A · Под текстом
>
> UI только пока не оч мне нравится если честно
>
> Планы и документы

### Round 2

> A1 · Карточка
>
> надо еще учесть что надо мочь картинки вставлять и что возможно других людей я там тоже буду тегать
>
> Сначала поправить

### Round 3

> Пока тред открыт
>
> Да пока документ еще открыт. Пока не отравили ответы. Ну и потом в рид режиме тоже может смотреть
>
> Да, строить

## Reader and placement

- Use the existing Mac Docs popup and its own window. Start with a Markdown file that has a known Claude author session. Other files retain ordinary reading. Preserve all ways to open a document and the existing file name, Back, Find, zoom, Pop out, Close and focus behaviour. Add no dock section, second title bar, review footer or separate conversation pane.
- Keep the rendered document readable before the first question. An explicit selection shows the bubble at the end of its block. Keep Copy available. Select the bubble or type to open the field. Preserve the first character. In an empty thread list show **No threads yet** and **Select a passage to start a conversation.**
- Each conversation belongs to a source, version and place. Keep a stable thread ID, original quote, neighbouring text, block or figure ID and offsets. Keep each message’s author, time, recipients, pictures and version. Keep read state by viewer and drafts by viewer, document and thread.
- Underline the open passage. A folded card leaves one small mark in the margin. A bubble and number show the message count. A check opens resolved history and **Reopen**. Leave the text and reading position stable when another answer arrives.
- Two threads on one passage share one mark, e.g. **2 threads**. Show their first lines and counts. Expand one at a time. At narrow widths keep the mark reachable at the end of the passage if the margin cannot fit it.

| Selection | Position of the card |
| --- | --- |
| Text in one or more paragraphs | After the last selected paragraph. Keep all selected text together. |
| List | After the last selected item and before the next number. Align the card with the document column. Preserve numbering. |
| Table | Mark the cells. Place the card below the complete table. |
| Code block | Mark the selected text. Keep the block intact for copying and put the card below it. |
| Diagram | Anchor the whole figure and put the card after its caption. Clicking the diagram still enlarges it. |

## One field and the live cycle

Keep a single primary action for the current step. The example times show visible progress and ordering. They are illustrative, with no guaranteed response time.

| Moment | Visible state and behaviour |
| --- | --- |
| Selection or draft | **Ask** is primary. **Fix this**, **Save note** and the paperclip share its row. No preliminary choice of type. A reply starts in **Reply…**. |
| 0.2 s, question submitted | Echo the message at once with **Asking Claude…**. Allow more notes and questions immediately. Each has a separate draft and status. |
| 3 s, answer in progress | Show **Answering**, the text as it arrives, a caret and **Stop answer**. Use a read-only aside of the author even while the author works. No extra window or session list entry. Stop ends only this answer. |
| Answered | Keep **Reply…**, **Fix this** and **Resolve**. One press of **Fix this** sends the selection, conversation and pictures to the original author for a change. Asking alone never authorizes an edit. |
| Long answer | Show six lines of the 30-line example. **Show 24 more lines** expands the rest in place, including the code block and list. **Show less** folds it. Keep the reply row available. |
| After two minutes | Show elapsed time and the last real activity, e.g. **Reading the timing table · 2 min**. Keep **Stop answer**. Continue other conversations independently. |
| Author busy | The edit enters the author queue. Show **Queued** or **After the current operation** with **Cancel**. Do not interrupt a tool. Attach the menu directly below the first message’s ellipsis. **Open session** leads to the original session. **Delete thread** is separate from **Resolve**. |
| 20 s, example edit complete | The agent has written the file. Show **Saved to file just now**, **Before**, **After**, **Show change**, **Undo change**, **Reply** and primary **Looks good**. Fold the earlier messages behind their count. Mark this thread **Check edit**. |
| Closed | **Looks good** closes the conversation and shows the new text. **Resolve** closes a discussion. Keep the history and its pictures readable. Neither action approves a document or marks a version reviewed. |
| Note | **Save note** keeps text and pictures private. The margin says **Note**, the list says **Private note**, the card says **Only you**. **Edit** reopens the note. **Send 1 note** or **Send 3 notes** sends only unsent notes. Show recipients and picture scope before delivery. A live question or edit never goes twice. |
| Session closed | Show **The author’s session is closed.** Keep **Save note** and **Choose session**. Do not silently redirect a request. |
| Questions unavailable | If the author cannot start a read-only conversation, explain that questions are unavailable. Keep **Save note** and **Ask a person** where allowed. |
| Offline or refused | **Offline · Draft kept on this Mac**. Keep text, recipients and local pictures. Reconnect and retry explicitly. A refused send keeps its draft and reason. |

## Changes, versions and navigation

1. **Fix this** permits an immediate edit under existing rights. Later work can depend on that file. Keep the version on screen still during review. Ordinary reading retains automatic reload. Show **Updated · 2 passages** and **Compare**. **Show change** opens the changed passage in context. Keep scroll, selection and drafts across comparisons.
2. Serialize edits per document. Recheck the selected passage before each write. Record the actual old and new wording. Follow a unique match. For an uncertain match show **Place changed**, the original quote and **Compare**. Allow **View original** and **Select new place**. Keep late replies with their original version.
3. For competing changes pause the affected request. Show both instructions, **Same passage changed**, **Cancel request** and **Compare**. **Undo change** reverses only this edit when the current passage still matches. Never overwrite a later edit to undo an earlier one.
4. Keep navigation in one header. The example has **5 threads** and **1 needs you · Check edit**. Use **Check edit** in the margin and list too. Count each pending edit once. Waiting on a colleague and unread advice add no amber count. Previous and next move in reading order. **All threads** filters by state and opens a passage directly.
5. Keep unread dots until the viewer reads the reply. Do not scroll, expand another card or take focus on delivery. **Mark reviewed** records reading a specific version. Changes make affected content unread again. Resolved belongs to a thread. Approved belongs to an explicit decision about a version.

## People and access

| Event | Rule |
| --- | --- |
| Address a message | Type **@** at a word boundary in the first message or a reply. Offer eligible workspace people and the author. A picked name is one token with a stable ID. A typed name alone grants no access. With no other people show **No other people in this workspace.** and keep the author. |
| Choose recipients | **Ask** defaults to Claude. Use **Ask @dana**, **Ask @dana and @sam** or **Ask @dana and Claude**. For more than two use **Ask @dana +2**. Keep all tokens visible and the full list in the tooltip and accessible label. Show **Fix this** only when addressing the author alone. |
| Before sending | Show **They’ll see the passage, thread and all pictures, including old ones.** Leave **Include whole document** off. Turning it on adds a read-only copy of that version. Outside links stay inactive. Never share other threads, private notes, unrelated session messages or local paths. |
| Send | Notify each addressed person once and put one question in their **Needs you**. Keep the people in one conversation. All invited people can see its shared history and subsequent messages. Only addressed recipients get a request to answer. A question to people alone leaves Claude silent. |
| Guest opens | Open the same passage from **Needs you**. The guest can reply with text or pictures, **Send**, or choose **Later**. They cannot request edits, accept, resolve, approve or invite. On **@**, show **Only the reviewer can invite people.** |
| First reply | Clear only this guest’s waiting item. Keep the guest’s link to the thread. They can still read and write while the thread is open, including after sending more replies. Closing a window leaves the thread open. |
| Partial reply | Before replies use a clock with **2 people** and **Waiting for 2 people** in the list. After one answer show the unread dot and **@dana replied**. The list also says **Waiting for @sam**. The card shows the elapsed time. After two days it still says **Waiting for @sam · 2 days**. Work continues. |
| Advice | A person’s reply never runs an agent, approves work or starts an edit. Include it when the reviewer next asks Claude. Keep guest replies distinct from the existing private question delivery route. |
| Resolve or Looks good | Keep exactly the shared scope available, including older pictures and any shared document copy. Display **Resolved · Read only**. Remove the reply field and reject writes in the core. Reopen restores writing only for people who retain access. |
| Take back or leave | Only **Take back** for that person or leaving the workspace fully ends access. Keep withdrawal available after a reply and after resolution. Remove the waiting item and deny all further reads, including pictures. Show **Question to @sam taken back** or **@dana left the workspace** and **Access ended**. Keep history for the reviewer. Never substitute another person. |

The existing **Ask a person** form remains a separate private, one-person question. It has a 700-character question, a quote and an optional temporary document. The shared thread needs multiple invitations, durable per-person permissions, pictured replies and read-only history. Check membership and scope when sending and on each subsequent read or write.

## Pictures

- Use the Mac chat composer’s paste, drop and **Attach** paperclip with **File**. Accept a screenshot, image file or several pictures, with or without text. Support **Ask**, **Fix this**, replies and **Save note**. Place removable preview chips above the text. A chip’s × removes only that picture. A picture-only draft becomes empty after its last picture is removed.
- Support PNG, JPEG, GIF and WebP previews. Follow chat’s 8 MB image limit. Show **Could not attach trace.png. Image is over 8 MB.** immediately for that file. Preserve valid files. Errors stay until dismissed or sent. Show a spinner for pending uploads and **Wait for the attachments to finish uploading.** Disable sending until ready.
- Use chat thumbnails below the words. Hide names on pictures from people. Show images named in the agent’s reply in first-mention order, up to four distinct images. Show a single middle-truncated file name below each agent image. Avoid path disclosure.
- Keep the original sent image for each version, including images the author later replaces. Check the invitation when serving it. **Image not loaded** retries on reconnect. **Image not found** occupies the same tile when the file is gone.
- Click a thumbnail or agent image link to use the chat viewer with zoom out, **Fit**, zoom in and **Close**. Never expand an image on its own.

## Dimensions and roles

Use the Mac interface font setting, the Docs renderer and theme roles at runtime. All sizes below are points at the default setting. The popup uses the existing 80% panel. The page shows its content at 1000 × 800 and a separate 900 × 760 window.

| Element | Geometry | Roles |
| --- | --- | --- |
| Document | 680 prose width, 13 pt default, line height 1.55. Keep document headings, lists, wide tables and code. | `background`, `foreground`, `text2`, `muted`. Default JetBrains Mono. Follow the user’s font choice. |
| Header and navigation | 44 high, 15 pt icons. The example thread list is 402 wide, with 6 padding and 9 radius. | Quiet controls use `muted`. Current row uses `selected` with a 2 pt leading `accent` bar. |
| Passage | Mark 24 beyond the column, 14 icon, 11 caption. Use a 1 pt underline while open. | `accentInk` for active mark and unread dot. `warningInk` for the whole pending count and **Check edit**. Never apply the code editor’s full amber band to prose. |
| A1 | One 1 pt border, 8 radius, 8 below the passage, 16 below the card. Posts use 8 top, 12 sides, 9 bottom, 10 gap. | `background`, `borderStrong`, `border` between messages. Flat rows with a `surface1` reply strip. |
| Speaker | 25 avatar, round for people, 7 radius for Claude. Use different initials for @dana and @sam. 12 semibold name, 11 time, message text at 95% of body size. | `surface3`, `foreground` and `muted`. Name and shape identify the speaker without colour or a photo. |
| Field | 7 radius, 10 vertical and 12 horizontal padding, 35 minimum typing height. 5 radius reply field. | `accent` focus and primary action, `onAccent` label. Use `accentInk` and accent wash for mentions. Apply a dashed outline during drop. |
| Images | Default row 20. Draft previews are two rows high, 40–80 × 40. Sent images are four rows high, 80–160 × 80. Multiply height by aspect clamped to 1–2. Wide example 160 × 80, tall 80 × 80, third 128 × 80. Crop from the top, wrap with 8 gap. | Hairline `border`, 5 radius. Use `dangerInk` for attachment errors. |
| Comparison | Stack Before and After in the same card. Use 57 for the label column. Keep one primary action. | `dangerInk` and `successInk` with their tone backgrounds. Keep timestamps and ordinary progress muted. |

## Keyboard and conflicts

Make every action reachable by keyboard and pointer. Keep keys in menus, tooltips and Pane Keys. Buttons, rows, fields and hints carry no printed shortcuts. No new global binding.

| Input | Effect and precedence |
| --- | --- |
| Type after selecting text | Open the field with the first character. Preserve native selection and Copy. Do not invoke letter commands in the field. |
| @, ↑ ↓, Return | Pick a recipient at a word boundary. Completion takes Return first. Escape dismisses it. The separate chat composer retains its @ file picker. |
| ⌘V, ⌘C | Paste text or pictures into the draft. Copy a selection. Retain the Mac edit commands. |
| Return, ⇧Return, ⌥Return | Ask or reply from a field. Shift or Option inserts a line. Find and an open picker take precedence in their fields. |
| ⌘Return | Submit the focused message. Do not trigger Fix this or send a batch. Sheets, Agents and terminal review keep their own bindings elsewhere. |
| Tab, ⇧Tab, Space | Traverse controls both ways, including pictures, menus, sharing, Stop and Undo change. Space activates the focused control or types a space in text. |
| ↑ ↓, Return in the thread list | Move and open. Keep native motion for text, scrolling and figures outside the list. |
| ⌘F, ⌘G, ⇧⌘G | Keep Find and next or previous match. |
| ⌘=, ⌘−, ⌘0 | Zoom or reset the document. An enlarged diagram owns +, −, 0. Viewer zoom affects only its picture. |
| Esc | Dismiss the topmost viewer, enlarged figure, picker or Find. Leave the field with its draft saved, then fold, then close the popup. Do not stop the author. |
| ⌘/, ⌘W, ⇧⌘O, ⇧⌘J | Keep Pane Keys, Close, Pop out and Switch Popup Focus. |

## Delivery contract and boundaries

- Extend the existing SDUI `document` with optional `review` state. Reuse header buttons, lists and menus. No new top-level node. Send source, displayed and latest revisions, capabilities, anchored threads, messages, progress, unread and per-person state, image references, comparisons and permitted actions.
- Patch review state by ID through the document bridge. Keep the current body, focus, scroll and drafts. Send the operation, source, thread, selected place, expected revision, text, recipient IDs and token ranges, picture references and share scope. Retry with the same request ID. Validate rights and the expected revision in the core.
- Preserve the existing Docs passport outside review. The only change to automatic reload is the held revision during a review. Keep Open Doc, Materials, the original private Ask a person route, required ask documents, session transcript, Wiki, Factory gates and stored copies, and editor review intact. The approved page lists every baseline row. Update the screen passports with the implementation.
- Round 1 chose one reader with conversations under the text over a second pane. Round 2 chose A1 over a margin note and alternating chat. Round 3 added pictures, multiple people and continuing access. Earlier alternatives are in the history before export.
- Later, share the source, version, place, thread and state model across readers. Code needs a single-column diff, old and new line anchors, changed words and file marks. Design pages need a board or region selection that does not activate the controls under it, plus comparison at that place. Neither reader ships here. Codex sessions, iPhone and iPad also follow later. No general editor, document history or new outline is included.
