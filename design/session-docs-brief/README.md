# Session docs brief

Design pass for "session docs", 1 Dec 2026: one button in a session that lists that session's docs, Waiting and Shown earlier. **Status: ruled by the user on 1 Dec 2026**: direction A of round 1, then the final set of round 2 with the four designer calls. The agreed design and its rules: `design/features/session-docs/` (`rules.md`, `boards.html`). No product code yet.

Canvas "Clubmate · Session docs": https://claude.ai/artifact/MQ63Dqy6tqUz4fPuBr4cGD (pages Today, Language, Round 1, Round 2 · final A). Chat: https://claude.ai/chat/ddf46d08-6ae8-43d2-8697-863742515761. Seed: the Today board (`Main`: 12 shots with captions) and the language boards `Agents-Mate-1280`, `Components`, `C-Components` with cm.css and c.css copied from the Ask doc canvas.

- `prompt.md`: the briefs as sent, one paragraph per round.
- `round-1.html`: round 1 as one self-contained page (three directions A, B, C and the spec), as the user saw it. It was built from `round-1.json`, a frozen record: its `R1-*.dc.html` paths are relative to this folder as it was then, and the boards are now in `design/features/session-docs/rounds/`, so a rebuild needs those paths.
- `today/`: 4 test-app shots of 1 Dec 2026 (the Debug build of the main checkout, Mate light, a fake agent; docs queued with `docs.open` from the CLI with `CLUBMATE_AGENT_SESSION` set to the calling session): two rows with "▤ doc", the popup on select, the header chip "▤ rules.md +2" with the doc card, the same at a 640 pt pane. The phone and iPad shots on the Today board are the ask doc brief's simulator shots of 30 Nov (`design/ask-doc-brief/today/`).

Round 1 took about 13 minutes, round 2 about 9 minutes; one exchange each, the tab closed after it.
