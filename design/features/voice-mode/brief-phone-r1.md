# Voice mode on the phone: brief for design round P1 (16 Dec)

## What exists
- The Mac has the live voice mode (commits 1330c2570, f92ecf6ec, 6e3a52a2d): `ruling.md`, `shots/`, `round-1.md`, `r1/`.
- The Companion has push-to-talk dictation only (`client/Companion/App/VoiceButton.swift`, `VoicePanel.swift`; the composer microphone in `Plugins/Agents/SessionDetailView.swift`).
- The user's reference: the voice modes of ChatGPT and Claude on a phone (`reference-chatgpt-claude.md`). "хочу похожий UX".

## The scenario
Hands-free from the phone: the user walks or drives, the phone is in a pocket with the screen locked, AirPods are in. The agent speaks the end of a turn, the user answers by voice, interrupts by voice, adds to the task while the agent works. The Mac is at home and does the work.

## Rules already made (do not reopen)
- The 12 states and the five-cell shape with its colour roles are the same as on the Mac (`ruling.md`). A phone screen is the Mac column at full width: header (session name) · log of both sides · stage (shape, live line, controls).
- All texts are English (user ruling of 16 Dec; the Russian words in `ruling.md` and `round-1.md` are out of date). Words the user says are shown as said: «стоп» / stop.
- Automatic end of phrase, undo window 1.5 s with a timer bar, barge-in by voice, «стоп» / «отмена» words, four soft sounds, a once-only open-microphone card.
- The voice always names its session and never moves the Mac's selection.
- Every Mac key action has a touch control: send now, drop the phrase, stop the speech, mute the microphone, turn the mode off.
- iOS facts: the mode starts only with the app in the foreground; it then lives with the screen locked; no CallKit; a Live Activity (lock screen and Dynamic Island) shows the state and has a stop control; an AirPods stem press arrives as microphone mute / unmute; a phone call pauses the mode.

## What the round must answer
1. **Entry.** How the user starts the mode from a session screen (and from the session list?), and what tells them the microphone will stay open.
2. **The voice screen.** Full-screen "call" (like ChatGPT / Claude) against a sheet over the transcript against a dock above the composer. Show listening, hearing, undo, working with a progress line, speaking, interrupted, asleep, error.
3. **Locked screen.** The Live Activity: lock-screen banner and Dynamic Island (compact, expanded), with the shape, the session name, the state, mute and end.
4. **Needs you while in the mode.** A permission request or a question card is spoken; how the screen shows it and which touch answer it has next to the spoken one.
5. **Asleep on the phone.** On the Mac the mode sleeps after 2 min of silence while the agent waits. In a pocket no touch can wake it. Options to show: it stays awake while the Live Activity lives; a stem press wakes it; the next turn end wakes it.
6. **iPad.** The same screen, or the Mac's column in the iPad split.

## Output
Three directions for point 2 with the other points on the pick, as boards in `design/features/voice-mode/p1/`, a round page `p1/round-p1.html`, and `round-p1.md` with the question for the user, the designer's pick and the open points.
