# Context handoff brief

Design pass on the context indicator and a Settings › Agents row for the automatic handoff limit, 2 Dec 2026.

The problem (the user's screenshot): the session header showed a ring "7%" and the popover "Context 7% [bar] 71k / 1000k" (window 1M), but automatic handoff (Handoff "Over 250k", the default) ends the session at 250k. The new setting moves that point: 100k–500k, default 250k.

Canvas "Clubmate · context handoff": https://claude.ai/artifact/SARzaPEaHX1kd9zycXj69x (pages Today: the real shots; Seed: the agreed compact header A and Settings › Agents boards; r1: round 1; r2: round 2, the limit Never). Chat https://claude.ai/chat/1078e4f0-2cff-4514-9952-0a94a2fc061e. Assets: cm.css `/_blob/d9c5e9ca716f1923f76be7e14e7bb4cd`, st.css `/_blob/62ebd16d8f9b9a96749b2630e55f6555`, shots `/_blob/18e0c1f212e66319031df51da8d5c619` (header), `/_blob/c6e66ff99a37fc0386946c9676cf4629` (popover), `/_blob/42da61293b02bfa8604373c6c8349567` (settings).

- `prompt.md`: the brief as sent.
- `today/`: test-app shots of today (header at 1280 Mate dark, the ring's popover, Settings › Agents).
- `r1/`, `r2/`: the rounds' boards as exported (`.dc.html`, `st.css` for the build; `r1/canvas.json` is the canvas index after round 2).
- `round-1.html`, `round-2.html`: each round as one self-contained page. Build: `node scripts/design/boards-page/build.mjs design/context-handoff-brief/r<n> design/language/html/assets design/context-handoff-brief/round-<n>.json design/context-handoff-brief/round-<n>.html`.

## Ruling (designer's pick, round 1; the user has not picked yet)

1. **Ring and popover (A · count to the handoff).** With Handoff Over or Either: fill = used ÷ min(handoff limit, window). The ring shows "28%"; the popover's Context row shows "28%" [bar] "71k / 250k". With Off or After landing: the window as today ("7%" · "71k / 1000k"). No new field for the ring.
2. **New popover row "Handoff"** (a `details` row): "at 250k, when a turn ends" (Over) · "at 250k or after landing" (Either) · "after landing" · "off". Window smaller than the limit: the Context row reads "71k / 200k" and the Handoff row "the 200k window ends first".
3. **Context panel (⌘I):** one line, "71k of 250k · hands off at 250k, when a turn ends · window 1000k".
4. **Tone:** `warning` from fill 80 (200k at the default), as today; no red. Past the limit fill caps at 100 (ring "100%", amber), the row keeps the real tokens ("268k / 250k"). While that turn runs the Handoff row says "when this turn ends".
5. **Held handoff:** the Handoff row says "waits for 2 queued prompts" · "waits for your draft" · "waits for 3 open items", and the header gets the amber badge "handoff waits" (the slot of "context full"); it goes when the reason clears.
6. **Settings › Agents:** row "Hand off over", select 100k · 150k · 200k · 250k · 300k · 400k · 500k; the menu marks 250k "default", the button shows the value alone. Hint: "Sessions with Handoff Over or Either move to a fresh session past this, when a turn ends. Running sessions follow it too. The context ring counts up to it." Place: its own section "Handoff" after the New sessions rows (after "Close finished sessions after" and "Plain language"), before "Review the next landing ahead".
7. **640:** the ring drops its % as agreed, so the fill alone counts to the handoff. **Phone:** no new board; it draws no ring, and the Handoff row reaches it as data if it shows the details rows.

Not picked: B (window + a mark at the limit; the ring still says 7%; needs a mark field), C (room left, "179k" on the ring; needs `context.text`).

## Round 2 · the limit "Never" (the user's ruling: "Never" after 500k; new sessions then start with Handoff Off; the "Over …" choice reads "Over the limit (Never in Settings)")

1. **Ring and popover with Never:** the window is the only end, so every Handoff mode shows the window fill as today: ring "7%", Context row "7%" [bar] "71k / 1000k"; `warning` from fill 80 of the window; no "handoff waits" badge; no new field.
2. **Handoff row with Never:** Off "off" · After landing "after landing" · Over (from before) "off (limit Never in Settings)" · Either (from before) "after landing (limit Never in Settings)".
3. **⌘I panel line with Never:** Off "71k of 1000k · no handoff" · After landing "71k of 1000k · hands off after landing" · Over "71k of 1000k · no handoff (limit Never in Settings)" · Either "71k of 1000k · hands off after landing (limit Never in Settings)".
4. **Settings row:** "Never" is the last option, under a divider; the button shows "Never"; the menu still marks 250k "default". While Never is picked the hint is "No session hands itself off for its context. New sessions start with Handoff Off. Running sessions follow it from their next turn end. The context ring counts up to the window."; with a size picked, the round 1 hint. The section stays "Handoff".
5. **Running sessions:** confirmed: a change applies from each session's next turn end, Never included; a pending or held handoff is dropped at that turn end.

Open (designer's note): going from Never back to a size hands off every session already past that size at its next turn end. The designer suggests a line about it in the hint or a confirmation when the setting changes.
