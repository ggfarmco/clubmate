# Voice latency

How long the cleanup of a dictation takes, before and after it moved to the agent of the role `dictation` ([voice § Cleanup](voice.md)). Measured on 30 Dec 2026.

## Result

| build | agent and model | median | p90 | max | original words inserted |
|---|---|---|---|---|---|
| before (`ed5cf5618`) | Claude, Haiku | 657 ms | 712 ms | 782 ms | 0 of 20 |
| after | Claude, Haiku | 689 ms | 801 ms | 886 ms | 0 of 20 |
| after | Codex, `gpt-6-luna`, low effort | 727 ms | 1237 ms | 1483 ms | 0 of 20 |

- The number is the time from the recognized text to the clean text: `clean=…ms` of the `dictation` line in `voice.log`. The recognition before it is the same in all three (about 0.3 s).
- The limit is 3 s. After it, or after an error or an empty or implausible reply, the original words go in.
- The first phrase after a start of the core takes 687 and 700 ms with Claude, and 942 and 998 ms with Codex, since the recording warms the process up (`agents.text-warm`).
- The provider moves the numbers more than the code does. One series of Claude alone, a few minutes earlier, had a median of 1255 ms on the same build. So compare only series that ran interleaved.

## How it was measured

- A Mac with an M5 Pro, recognizer whisper-turbo, a core with its own state folder for each build.
- 20 short invented phrases: 7 Russian, 7 English, 6 Russian with English words. The macOS voices spoke them once, and each build got the same recordings as 16 kHz PCM, in real time.
- The three variants ran in one series, in a random order for each phrase. So a slow minute of a provider hits all of them.
- 20 phrases give a rough p90: it is the third slowest one.
