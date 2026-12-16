# Voice mode on the phone · design round P1 (Claude Design, 16 Dec 2026)

- Canvas: https://claude.ai/artifact/3zr9owFfKZtLuqBJ2v7t7Y (pages `p1`, `p2`; same canvas and chat as round 1: https://claude.ai/chat/c0c4f511-868d-3a45-8ef6-1f5f6b97905d).
- Brief: `brief-phone-r1.md`. All texts are English (user ruling of 16 Dec).
- Round page (all 9 boards): `p1/round-p1.html`. Boards (`.dc.html`): `p1/P1-*`, `p1/P2-*`. One page per direction: `p1/dir-A|B|C.html`, `p1/board-compare.html`, `p1/board-P2-1..5.html`.
- Not verified: the boards were checked by reading markup and by a headless-Chrome render; nothing was tried on a device.

## Round P1: the voice screen (brief point 2)

| Dir | Pitch | Cost | Designer | Mine |
|---|---|---|---|---|
| A · Full-screen call | The Mac voice column at full width: header (session), captions, 72 pt shape, fixed Mute / End, an action row above them | no transcript on screen (one tap away, proposal) | **A** | **A** |
| B · Sheet | Tall sheet holds the stage; 4–6 lines of transcript stay above | medium mis-tap risk (sheet drag vs scroll) | — | — |
| C · Dock | Dock above the composer grows from one line to the full stage; transcript is the log | controls move, text field right under them | — | — |

**Why A (designer):** the phone is in a pocket and is read in glances; A alone reads at arm's length and its controls never move. **Mine:** same; it is also the ruled anatomy (header · log · stage) with no split. Reference: the same as ChatGPT / Claude voice (one surface, few controls).

## Round P2, on A

| # | Point | Answer drawn | Designer | Mine |
|---|---|---|---|---|
| 1 | Entry | A voice button next to the composer mic starts the mode for this session (the composer mic stays one-phrase dictation); a green mic and "Voice on" in the session header while on; long-press menu and a swipe action on a session row are proposals | as drawn | as drawn; drop the long-press menu if the user wants less |
| 3 | Live Activity | Lock-screen banner (shape, session, state word, one line, Mute, End), island compact (shape + state word), minimal (shape), expanded; Paused for a phone call shows End only | as drawn | as drawn |
| 4 | Needs you | Permission and question read aloud; touch Allow / Deny and option buttons beside the spoken words; a second session = one quiet amber line, no modal, no sound; buttons on the lock banner are a proposal | as drawn | as drawn |
| 5 | Asleep | (i) never sleeps while the Live Activity lives, (ii) AirPods stem press wakes, (iii) next end of an agent turn wakes | **(ii)** | **(ii)** |
| 6 | iPad | The Mac's 400 pt voice column next to the transcript; full-screen call only when the iPad is propped or carried (switch is a proposal) | column | column |

**Why (ii) (mine):** it keeps the Mac rule "only the user wakes it" (`ruling.md`) and the 2-min sleep; (iii) breaks that rule and may never fire; (i) costs battery with the microphone open all day. Risk: on iOS the stem press reaches the app asleep only if the app holds its audio session with the input muted (needs a device check).

## Open points
- Mute: drawn as "close the microphone" (faint look, Unmute on the Asleep screen); the plugin has no muted state today, so the word "Muted" is a proposal. On the Mac, Esc only drops the phrase.
- First-run card: the designer did not know where the detector runs: on the Mac plugin. Whether the phone sends only speech or all audio to the Mac is open ("phone sends only speech" is a proposal).
- Spoken answers on the boards (allow / deny, yes / no, one-two-three): the plugin accepts allow, approve, deny, reject stems in Russian and English (`plugins/voice/assistant.go`); the exact words on the boards are not checked against it.
- «Stop the agent?» is drawn as Listening; the plugin may keep Working there.
- Round 1 board R1-4: spec keys lost their small-caps style (designer's note, not fixed).
- Companion rules: store-build compatibility (`docs/remote.md` § Compatibility with store builds) applies to any new rpc or field the phone needs.
