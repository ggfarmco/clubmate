# Card #54: decisions and documents of a card. Architecture

Status: round 2, after Arch-2's challenge (changes are listed at the end). Base: main aa0bcdcb2. All checks were read-only (code and a copy of the board's data); no build or app was run.

What the code does today is in `docs/factory.md` (§ Documents of a card, § Screen). Where this file differs, the code went another way:

- The hash of a copy covers the extension, the bytes of the file and the images. The main file is named by the document and the time of the copy, `Design Dec 23 17-00.html`, not by its version.
- `agents.new` got no field `reads`. The session derives the folder from its own card and adds the Claude rule by itself.
- The request keeps no `sent`: `agents.answer` marks the prompt that it queues, and the log of the session is the only source of an answer.
- Files that could not be copied in time stand in `late` of `docs`, not in `docsLate`.
- Documents stand before Decisions on the page.
- Beside the stored facts of the origin, git is asked again at each send to a team server.

## 1. Main idea

1. **Decisions are computed, not stored a second time.** The stored verdicts (`Request`) and the timeline already hold who, when, where and the words. One pure function makes the rows. Only what is stored nowhere today gets new state: decisions an agent names, and the text of the user's answers.
2. **A document version is a copy that Clubmate owns.** It is made when the agent names the document and when a gate opens and is answered. A row opens the copy, never the working file.
3. **Answers are pulled, not caught.** Factory stores a reference to the question when it is asked. It reads the answer from the agents plugin until it gets a definite reply. An event only says "read now".

## 2. Stored state

New key per card, `dossier/<ws>/<card>`, loaded with the other keys of the workspace:

```
Dossier   { filled, documents[], decisions[] }
Document  { id fdoc_, kind design|plan|spec|other, name, versions[] }
Version   { id fdv_, tree, place, ext, title, size, step, run, by, at, named, origin, noCopy }
Origin    { path, place, ignored, dotted, known }     facts for sharing, taken at copy time
Decision  { id fd_, step, run, round, by, at, what, why, rejected[{what, why}], replaces }
```

New optional fields of `Request`: `ref` (opaque, from the Executor), `answer {state, by, at, text, fields[{title, text, values, other}]}`, `docs` (version ids at the gate), `docsAtOpen`, `docsLate` (hash and path of a file that could not be copied in time).

The name `kept` is taken (`Card.Kept`: the user kept the card open), so the module, key, folder, struct and wire kind are named `dossier`.

- Why a new key and not fields of `Card` or `Entry`: an older build rewrites cards and whole timeline chunks and would lose fields it does not know. It never touches a key it does not know. Closed requests are not rewritten, so the new fields there are safe, except for a request that is open during a downgrade.
- Permanent ids: verdict `fr_`, hand move and closing `fe_`, agent decision `fd_`, document `fdoc_`, version `fdv_`. #55 can link to all of them.

## 3. Copies

**Place:** `<plugin state of factory>/dossier/<ws>/<card>/<tree>/<place>`.
- `tree` is the hash of the content and of the image list, as `treeOf` in `viewer_docs.go` does it. The same content in one card takes space once: a later version with the same content gets its own file name as a hard link.
- `place` keeps the relative position of a Markdown file and its images, so the renderer needs no change. The main file is named by document and version, for example `Design v2.html`: this breaks only a link that a document makes to its own file name. Where the title comes from the document's own heading, the page still does not name the version (§ 6, Designer).
- Write to a temporary folder, then rename. Files are read-only.

**Opening:** `plugins/docs` adds one root to the scope of a workspace: `dossier/<that ws>`. Then `docs.open` (Mac) and `docs.read {path}` (phone) work with no client change.
- Rights: the content was inside the same workspace's scope when it was copied. Another workspace gets `not in workspace`, as now.
- The root is added in `scope`, not in `listScope`, so `docs.list` does not show copies.
- Rejected: `docs.open {from}`, as team papers use. The phone's `docs.read` has no such field, and store builds send only a path.
- Rejected: copies inside a workspace folder. They would show in git and in the file index, and a clean-up would remove them.

**Checks in `factory_step_done`, all before any change:** the file exists in `docRoots`; it is a viewable type; it is at most `docext.MaxBytes` (4 MiB); an HTML file names no relative or `file:` image (`img src`, `srcset`, CSS `url()`) that exists on disk. Each refusal names the file and the repair. A missing Markdown image does not refuse: it is missing in the original too.

**Order:** checks → copy → `dossier` record → card move. The record is written inside `leave`, after the claim check. A crash after the copy leaves an unused folder; a crash after the record is repaired by the agent's repeat: same document + same tree as its last version gives no new version, whatever the run.

**Identity:** `kind` + `name`, compared without case and extra spaces. A document that is only mentioned in the notes has no name: it joins the document whose last version has the same origin path, else it becomes a new `other`. When a later step names a kind and a name for that path, the document takes them and keeps its id.

**Deletion:** a copy goes only when the card record itself is deleted. Today that is one place, `dropCardLocked` (parts of a new cut). Won't do, Done, landing, a withdrawn draft and age delete nothing. A deleted workspace deletes nothing: Factory keeps its cards today too, and copies follow the card.

**Edit is off:** `docs/popup.go` offers the editor for every file in scope. For a path under `dossier/` it does not show the button and refuses the event.

**Agents read copies:** a card session gets read access to its own card's folder (a part: also its parent's). `agents.new` gets the optional field `reads`, accepted from the factory plugin only and stored in the session record, so start and resume build the same access and a handoff copies it. (`record.Reads` exists for night sessions, but `attach.go` overwrites it with the workspace folders, so use the rule list below.)
- Claude: a permission rule `Read(//<folder>/**)`, as night sessions have today. Not `AdditionalDirectories`: that grants writes too.
- Codex: no extra folder, because Codex would make it writable. Its sandbox should limit writes and not reads. **Not checked live.**
- qwen is no longer a runtime (`agent/gone.go`).
- Part A proves it with a live step on both runtimes, also after a resume and a handoff.

## 4. A gate and its versions

`stepDocs` stays the only rule for "what stands at this gate": the documents from `docs` first, then what the notes mention and the attachments. The gate page, the preview and the record of the answer read the same list. When the step named `docs`, it takes the named ones, the attachments, and a mentioned file only if its path already is a document of this card. When the step named none, it takes all that the gate shows, marked `named: false`. So `docs/factory.md` does not become a document next to a named design.

Times:
- when the gate opens → `docsAtOpen`. Gates open in five places (`enterFinal`, `askUser`, `request.go`, `committee.go`, `pract.go`), all inside `mutateGate`, where no copy may run. So one step of the pull pass does it: each open gate request without `docsAtOpen` is copied outside the lock and then stored. It survives a restart. No `docsAtOpen` = no claim about a change;
- in `settle`, before the lock, for every verdict (user, model, committee) → `docs`, stored in the same write as the verdict.

**Change of a card default:** documents that are only mentioned in the notes get a version too. Reason: goal 2 is about what the user saw. If the agent forgets the field, the user still saw the document.

- `docs` and `docsAtOpen` differ → the row says that the document changed while the gate was open. An agent can rewrite a file while it answers a comment at the gate (#39), and the phone opens a document without an event, so Clubmate cannot know which of the two texts the user read. It must not claim that it knows.
- Hash first; write only when the content is new. An unchanged gate costs one read.
- A copy never blocks Approve for more than 2 s. If the hash is known but the copy is not made, `docsLate` keeps hash and path, and the pass copies the file later only if it still has that hash. Else the row says "no copy".
- The gate page still opens the working file. When that file is gone, it opens the copy.

**Fate of a version, computed:** approved or sent back = a verdict whose `docs` has the version. "Agreed by a reviewer" = after the version's step, a step that has a back move to it on the board moved the card forward; its back move = sent back by the reviewer.

## 5. Text of the user's answers

New command of the agents plugin, module `asking`, for the factory plugin only, hidden from agents: `agents.asked {session, request | turn}` → `{state, by, at, text, fields}`.

| State | Meaning | On the card |
|---|---|---|
| open | the user has not answered | nothing yet, ask again |
| answered | elicitation `accept`, or the ask doc was sent (also "not this approach" with its reason) | a decision |
| moved | the question went to an ask doc, which has its own request | nothing; the doc's request gives the row |
| closed | cancelled or dropped | nothing |
| gone | the session log no longer exists | "answer text not saved", only when the verdict says it was answered |

- **All five ways end in the same log**, so one reader covers the card page, the decision flow, the chat, the document and the phone.
- **Text question (no request id):** the reader takes the prompt that starts the next turn, if it is not `relayed`. `actor=user` does not prove it: of 1399 prompts in the card sessions, 1366 are step prompts and wakes marked `relayed`.
- **A text answer from the Factory page** is `relayed` too, because a plugin sent it. Factory has the text, so `answerCommand` stores it as `sent` on the request before the call and makes it the `answer` when the call succeeds. After a crash between the two, the reader compares `sent` with the relayed prompt that starts the next turn: equal = answered, else closed. No new mark in the agents log, no change in its queue. For questions with an id the log stays the only source.
- **`open` always ends.** An elicitation without a close entry is `closed` when it is not in the live pending list of the session (after a restart that list is empty). A text question is `closed` when the next turn was started by another prompt, or when the session ended. An ask doc has its own final states. `open` is returned only while the question is really on the screen.
- **Last try:** a call that fails is repeated with a growing pause for 24 hours, then the state is `gone`.
- **Caller:** the command answers only a call through the factory plugin with no session (`Via`, `Agent`, `Caller`), else an agent could read the answers given in another session.
- **Who answered:** an elicitation entry always has the actor `user`, also when a parent session answered. The entry gets an optional `by` for that case. An agent's answer is not a user decision.
- **When Factory reads:** on `answered`, on a drop, at the end of a run, and in each pull pass for closed questions that have a `ref` and no definite `answer`. The passes continue after a restart, with a growing pause. A failed or timed-out call stores nothing.
- `answer.state`, not `Verdict.Kind`, decides if there is a row. This repairs a real race: when a session closes just after the answer, Factory records `dropped`.
- `asks()` today overwrites an open question of the same run when another id arrives. It must close the old request and open a new one. The ask-doc transitions (`goneTo`, `holdDoc`) stay.
- Old questions have no `ref`: the row says "answer text not saved" (card default). A model's answer is already in `Verdict.Notes`.
- **Executor seam:** new method `Asked(ctx, ref) (Answer, error)` and field `ExecEvent.Ref`. (`Asked(run) bool` exists, so the name must differ, for example `AnswerOf`.) No other factory file learns about sessions. `noExecutor` in `viewer_lens.go` gets the method.

**Check on the board's data:** 26 of 26 user answers with an id were found with their text; the 3 dropped ones with an id are `cancel`. Not checked live: a text question answered from the Factory page, an ask doc on a card (no stored request has one).

## 6. Rules of the decision rows

`rules_decided.go`: (requests, entries, agent decisions, versions, board, card end) → rows. No I/O.

| Source | Row |
|---|---|
| gate verdict approve / revise / send back | one row, with the gate's name, the words and the versions |
| the move or mark that the same press wrote | no row |
| question with `answer.state = answered` | question + answer |
| hand move | one row; its "skipped by hand" mark belongs to it |
| Won't do, and "keep" on a suggestion to close | one row with the reason |
| verdict by a model or a committee | a row marked as decided for the user |
| agent decision | a row with why and what was rejected |
| `dropped`, "Board changed", posts, ordinary moves | no row |

**Replaced:** an agent decision by `replaces`; an Approve by a later Approve of the same gate; Won't do by a reopening. The old row stays and names the new one.

**Check on the board's data:** each of the 77 gate verdicts matches exactly one timeline entry. Of 36 user moves, 34 pair with a verdict and 2 are real hand moves. So old cards need no migration of decisions.

The page function (`view_decided.go`) only draws rows: two `list` sections above the thread and below the question, absent when empty. Document rows use `openDoc` with the copy's path, as the gate list does. The Designer decides counts, look and folding. The new ids and actions go into the watcher allow-lists of `viewer_page.go`.

**The Designer must know:** documents with `named: false` are a separate, weaker group (in old cards all are); two versions of one document can have the same title on the opened page, so the row must name the version clearly; a copy has no Edit; a watcher sees old versions as closed rows (§ 9).

## 7. Commands and prompts

`factory_step_done` gets two optional fields:
- `docs [{path, kind, name}]`, at most 6;
- `decisions [{what, why, rejected[{what, why}], replaces}]`, at most 10; `what` 200 characters, the others 600.

**A repeat of the call** (after a crash between the record and the card move): the decisions of the same run **and the same round** replace the earlier ones. The run alone is not enough: a card that comes back to a step continues its run (`claim.Reuse`), and round 2 would delete the decisions of round 1. `round` is the time of the claim, which is new each round and stays the same in a repeat.

The reply names the result: `documents: ["Design: version 3", "Plan: new document"]` and the `fd_` ids. So an agent sees at once that a changed name split a document. The prompt list and `factory_card` carry the `fd_` ids for `replaces`.

`factory_card` returns `decisions` and `documents` with ids, fates and copy paths. A step prompt gets the last 8 decisions and the newest version of each document with its path, plus one line that asks for the fields. Texts in `plugin.json`, `factory_rules` and `docs/factory.md`, `docs/docs-viewer.md`, `docs/agents.md`, `docs/privacy.md` and `docs/privacy-mac.md` (copies and answer texts stay on the Mac) change in the same commits.

## 8. Old cards

One background pass per workspace after the update, one card at a time. `filled` marks each finished card and a workspace mark ends the pass, so a restart continues it. It takes what each step's gate would show, skips files from another card's folder, and makes one version per file. Over 4 MiB: a row with "no copy". A version is "approved" only if the file's change time is not later than the answer; else it has no mark.

Trial on the board's data: 128 documents on 40 cards (86 from the card's own folder, 37 repo files, 5 over the limit); 21 are already gone.

## 9. Team boards

- New record kind `dossier`, one per card: documents, versions, agent decisions.
- **Only the newest version of a document is sent.** Older ones are rows without a file ("The older copy is on the owner's Mac"). Today a watcher gets only the file that a step shows now; a watcher who joins late must not get versions that were sent back. This also keeps the board's space as it is.
- **Removal:** `ofTheseCards` in `feed.go` must know the kind, in the same case as `docs` and `entry`, else the record stays on the server when the card leaves the board. The server frees a blob when no record names it (`freeFiles`), so old blobs go with the record that replaces them. On the watcher's Mac `dropPapers` must count the papers of this kind. New optional field `docs` in the wire request.
- Why a new kind and not more fields in `StepDocs`: a viewer checks the envelope against the body. New blobs in an old kind would make an old viewer drop the whole record. An unknown kind is skipped by an old viewer (`draw`: `Check` fails → continue), and the server checks only the seal.
- Sharing is judged at publish time by the stored `Origin` facts and the present `Folders` and `Hidden`, because the source file may be gone. Unknown facts = not shared. The masks run on the copy.
- The **text of the user's answers is not sent**; the watcher's row says that the question was answered. This text was never on the wire, and the card says that a watcher sees no more than before.

## 10. Another Mac (the premise that was not confirmed)

In v1 a step runs only on the Mac that owns the board (`Run.Where` is always `local`). Copies are there. A watcher gets them through the board server under § 9. If a board moves to another Mac, old rows stay and say that the copy is on the other Mac; nothing opens a wrong file.

## 11. Store builds

Read from the code, no run:

| Build | Where the card page is | Blocks and copies |
|---|---|---|
| 1.3 (1977) | the Factory tab | shown; a copy opens by path |
| 1.0, 1.1, 1.2 (1466, 1512, 1825) | no Factory tab; Factory is a row in More, its lists open pages; the board itself is not drawn (no `board` node) | `list` and `openDoc` are known, so a card page that opens shows them |

Not checked: that a card page really opens from More in the three older builds. The Designer draws the phone for 1.3 and later. `make store-contract` must prove the nodes, and the developer writes the result per build in the thread.

## 12. Structure

- **New module** `plugins/factory/internal/dossier`: owns the `dossier/` keys, the folder and its lock. Files: `dossier.go`, `store.go` (copy), `rules.go` (identity, versions, HTML image check), `ports.go`. Calls: `Name`, `KeepShown`, `Decide`, `Of`, `Drop`. This needs the user's yes → condition `map-change`.
- `plugins/factory` has no `MODULES.md`. Do **not** add one here: archlint would then demand a row for every file of the plugin. That is its own structure card.
- One new contract between plugins: the folder name `dossier`, defined once in `plugins/internal/factoryapi` and used by factory and docs.
- `keepShown` and the pull of answers do disk work and calls before any lock.

## 13. Parts for the plan

| Part | Holds | After |
|---|---|---|
| A. Copies | module `dossier`, docs scope, `reads` for sessions, `docs` field, gate versions, old cards | – |
| B. Answers | `agents.asked`, `by` in the log, `ref`, `sent`, pull, `asks()` repair | – |
| C. Page and agents | decision rules, `decisions` field, two blocks, `factory_card`, prompts, texts | A, B |
| D. Team boards | wire kind, sharing by origin, watcher page | C |

#47 and #50 touch `gate.go`, `request.go`, `step.go`, `view_card.go`, `viewer_lens.go`. Check what has landed before the plan. The outcome of "Discuss" (#47) becomes one more source in § 6.

## 14. Risks, for Arch-2

1. Two texts at one gate (§ 4): the row is honest, but it cannot say which text the user read.
2. A user who cancels a question and types in the chat gives an answer that is not tied to the question. It makes no row.
3. An agent that changes a document's name each round makes several documents. The reply of `factory_step_done`, the prompt line and the list of present names lower this; the origin path does not repair it when the path changes too.
4. The space grows without a limit, by the card's own rule. The five largest documents are not copied; the rest is small.

## Changes in round 2

Taken from Arch-2: the name (1), read access for agents (2), Factory stores its own text answers (3), a definite end for `open` and the caller check (4), repeat of `decisions` (5, with round added), mentioned files only when nothing is named (6), hash first and a late copy (7), removal on the server, privacy texts (8), the table per build (9), version in the file name and no Edit (10), the reply of `factory_step_done` (§ 14).
Different from Arch-2: the key of a repeat is run + round, not the run; a watcher does not get older versions at all, instead of a note for the picture gate.
