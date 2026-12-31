# Ask aside

Source: 68479776a, plugins/agents/aside{,_view,_send,_phone}.go and askdoc_aside.go.

| Today | Place |
| --- | --- |
| Ask about a passage, option, open decision, question or block | Parent message, decision or ask document |
| Quote and parent title, jump to parent, next aside, full page, beside, hide | Pin strip and header |
| Messages, prompt, stop, keep as session, close | Side chat and full session |
| Summary or last message, writing or empty, edit, close after sending, cancel or send | Send back form |
| Prefill answer or composer, append a note, comment, reply or document note | Parent question, chat or ask document |
| Parent closed or anchor gone | Refuse send and keep text |

Open agents.aside with session and optional aside. The client owns the column
and the unsent form. A returned draft stays with the parent until took.

## Related columns

| Route | Address | Client state |
| --- | --- | --- |
| agents.aside | Parent session and aside id, or the side session alone | Send back form, text and close option |
| agents.discuss | Session and item (task number or Factory request) | Current form and step |
| agents.beside | Owner and ref (wiki page, factory card or worktree of a terminal), optional session | Picker, file and review context, removed chips |

For an editor column, pass the absolute file path in `ref`, the worktree in
`root` and the review revisions in `base` and `head`. The selected session
must belong to the supplied worktree. A Factory column checks that the
session works on the named card.

On Mac, ⌘\\ quotes the selected passage or the last agent message. The side chat shows the quote before its first message and takes keyboard focus. The parent stays visible. The same message action is available on eligible older rows fetched from history.

On Mac, press ⌘⇧Return in the aside. Wait for Summary and keep Draft in its composer selected. Press ⌘Return to put the quote and summary in the parent composer. Send from the parent separately.
