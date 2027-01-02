# Card #104: people in a thread of a document. Architecture

On top of #103. Looks, words and keys: [rules.md](rules.md) § People and access. How it works for an agent or a developer: `docs/agents.md` § People in a thread and `docs/docs-viewer.md` § People. This file keeps the reasons.

## Decisions

1. **The thread stores the access.** It has the list of its guests and the list of the questions to them. There is no other record of access, so one write changes all of it.
2. **A question to a person stays a record of `asking`**, but for a thread it gives only the notification and the row in Needs you. Nobody can answer, close or take it back past the thread.
3. **A guest has own routes** with the right `member`. The screen of the reviewer stays closed for them.
4. **The data of a guest is a structure of allowed fields** and not the view of the reviewer with fields removed. So a field of a later card does not reach a guest by itself.
5. **A question to people alone is another action**, `invite`. It does not touch the answer of Claude, the copy of the author or the team key.
6. **The core numbers each membership** (`Member.joined`). Nothing else tells a person who left and came back from one who stayed: `give` clears the mark of leaving, and `Grant.Rev` also grows when the rights change.

## Who owns what

| Part | Owns | Does not |
|---|---|---|
| `internal/people` (core) | The number of the membership | Know threads |
| `docthreads` | Guests, questions, the copy for a guest, what a guest sees and may do | Send notifications, count Needs you |
| `asking` | One notification, the row in Needs you, the count | Decide on access, keep an answer of a thread |
| The page | The names in a field, the looks | Work out who is waited for: the words come ready |
| The Mac | The draft with its names and the box | |

Two ports: docthreads → asking (`Put`, `End`) and asking → docthreads (may this person read the words of this question now). Both stand in `plugins/agents/MODULES.md`.

## Sending

1. Read the people and check everything.
2. Write the files. With the box the version on the screen must be kept, else `no_version`.
3. One write: the message, the guests, the questions and, when Claude is asked, `Answer`.
4. Compare with `asking`; start the copy when Claude is asked.

The client makes the id of the message and keeps it on disk before it sends. The digest also covers the names and the box. The same id with the same digest is a success and compares again; with another digest it is `changed`.

The place of the passage in the copy comes from the page, since only the page knows it for the version on the screen. It belongs to the guest (`GuestCopy.Place`) and not to the places of the thread, which the changes of #103 work with.

## The comparison with `asking`

The thread is the truth. `waiting` puts the question; `answered` and `closed` end it and leave its notification as the way to the thread; `replaced`, a taken question and a person who left end it and hide the notification. Deleting a thread hides all of them, and the key of the thread goes only after that.

One thread compares once at a time, and it reads the thread inside that turn: an older one would else put a row for a person who answered already. Ends go first, so a person never has two rows. It runs after each write, at a start and 30 s after an error. There is no mark "sent", since each step can be repeated.

`asking` treats a question with `About.Thread` in its own way: it ends as delivered, so the reviewer gets no notification and no amber row; it lives as long as its thread; a person who leaves does not change it, since the thread decides that.

## States

| Event | Questions | Guest writes | Guest reads |
|---|---|---|---|
| A question | the old one `replaced`, the new one `waiting` | yes | yes |
| A reply | theirs `answered` | yes | yes |
| Later | no change | yes | yes |
| Resolve, Looks good | waiting ones `closed` | no | yes |
| Reopen | none comes back | yes | yes |
| Take back | theirs end | no | no |
| Left, or another `joined` | theirs end | no | no |
| The reviewer left | waiting ones `closed` | no | yes |
| Delete thread | all end | no | no |

The lock of the thread decides between a reply and Take back at one time. People who cannot be read give an error and no access.

## The guest

`agents.passage` draws the document and `agents.passage-thread` the conversation, for the same reason as in #102: a new message does not draw the document again. After the access ends the first one draws a page that says so. An error would leave the last page on the screen.

The row of Needs you carries `passage`, the id of the thread, beside its usual place, the page of the question. So an older Mac and a phone open a page that they know, and a new Mac opens the passage at once. The notification names only the question.

Not shown to a guest, and why:

- **The text beside the passage, the path, the version, the author, the session, the state of the answer.** The structure has no such fields.
- **Notes, also sent ones, and the answers to them.** They were written for the author of the document.
- **Before and After.** A change can be wider than the passage.
- **An answer that still comes.** The guest sees it when it is complete.

The copy of the whole document has no masks for secrets: the reviewer gave the text as it is. The passage alone and the messages have them, before the HTML is made.

A guest cannot write when the thread is over 192 KiB of the 256 KiB of a value, so that Take back always has room.

## What Claude hears

Nothing starts by itself. "Fix this" takes only what stood before the press, since the person allowed that and no more. A question to the copy takes all shared messages of the same snapshot, so a reply between a failed question and Retry is in it. The line that the words of colleagues are advice stands in the question and not in the system text, which is one for all copies of an author and keeps their cache.

## Restart and older builds

| Stop between | After the start |
|---|---|
| the files and the write of the thread | nothing was sent; the Mac sends the same id |
| the write and `Put` | the comparison puts the question |
| `Put` and the notification | `asking` sends it under the same id |
| a reply and `End` | the comparison takes the row away |
| a person left and came back while the plugin was off | another `joined`: no access |

An older plugin that writes a thread again loses its guests, and an older core that writes a grant sets `joined` to zero. Both close access and never open it.

## Left open

- A device of a guest with no line keeps the last page until it connects.
- A guest has no list of closed threads: the way back is the notification, for as long as the bell keeps it.
- The reviewer gets no notification of a reply. The dot and "@dana replied" say it when they open the document.
- Another person does not see the owner in the list of `@`, as in the form "Ask a person".
