# Mac chat performance on 27 December 2026

**Acceptance 6 is open. The user deferred the next series to integrated acceptance after all Remote workspace cards.** The user said «Я думаю пока можно забить а после всех карточек прогнать аккуратно и померять». The first series did not pass. This result alone no longer blocks #65.14 or #65. At 100 ms with three clients the combined CPU use of the core and Agents rose 18.8%. The limit is 10%. All four latency measurements passed.

| RTT, ms | Clients | main p95, ms | Part p95, ms | Change | main CPU, % | Part CPU, % | Change |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 0 | 1 | 127.33 | 71.91 | -43.5% | 17.45 | 12.02 | -31.1% |
| 0 | 3 | 121.45 | 71.18 | -41.4% | 13.39 | 12.64 | -5.6% |
| 100 | 1 | 175.45 | 123.36 | -29.7% | 15.78 | 12.31 | -22.0% |
| 100 | 3 | 171.92 | 124.75 | -27.4% | 13.61 | 16.16 | +18.8% |

[All 80 runs](chat-65.14.csv) give the two CPU times as percentages of one logical CPU. Each table cell is the median of 10 runs. Sum the two CPU percentages within each run before taking the median. Compute the p95 of 100 elapsed times per run by linear interpolation. The clock starts when the fake agent emits each marked line and ends at the end of the first Mac drawing pass that includes it. All 8,000 marks reached a drawing pass.

The separate Mac application process used 41.1–41.5% CPU across the four cases, up from 20.2–24.8% on main. This cost is outside the core and Agents limit.

## Setup

The card 65 baseline harness ran optimized Mac builds with separate test state and fake agents. The baseline was main 7da807f34. The candidate was the working copy on 0a7acbb5e with live rows and the per-view layout cache. The series preceded the Factory-only update 3aea942f2 and the last fixes for draft handling and scroll restoration. Run the next series on the integrated build. Record concurrent host load and separate the early and late blocks. The first series did not record host load, so it cannot establish the cause of the CPU change.

Each build started with 50 turns of 100 rows. Each measured answer emitted 100 marks at 50 ms intervals. The order was main, candidate, candidate, main. Each block ran five answers at each setting in order of 0/1, 100/1, 0/3 and 100/3. The Mac used a delay proxy with half of the stated RTT in each direction. As in the baseline, the two additional subscribers used direct sockets and drained the same session concurrently. The new clients opened agents.session with phone and pad environments. The old clients used ui.subscribe. These are protocol subscribers. Only the Mac draws the answer.

The probe used the existing TranscriptList drawing callback, read the current main pane and followed nested transcript nodes. It checked the two extra subscriptions before timing the three-client runs. No frame acknowledgement was sent.


The [raw results](chat-65.14/) keep all 80 original measurements. For the live screen the wire marker was absent. The end-to-end clock used agent timestamps and drawing passes directly.

## Restart check

After the first series the Mac layout changed to keep a pending scroll target through the empty initial table layout. The first restart test had lost the target during that layout. The test on the corrected build used a separate test profile and the fake agent. It typed `adwx`, scrolled five times, recorded the visible message, terminated the app, launched a new process and opened the same session. The two snapshots contained the same draft and message.

| Observation | Before exit | After restart |
| --- | --- | --- |
| Draft | adwx | adwx |
| Message | agent-2485 | agent-2485 |
| Message top in window points | -143.5 | -143.2 |
| Transcript top in window points | 56 | 56 |
| Loaded rows | 140 | 140 |

## Deep restart after review

The updated test app used a direct connection to its isolated core and the same long session. After scrolling back, the app had 840 rows loaded. A new process opened the session with the same 840 rows and the draft `adwx`. Message `agent-2103` was at 464 points before and after restart. The visible tool line for Case40 moved from 68 to 67.6 points.

Closing a session also exercises a separate cache limit. The storage test opened 740 rows with row 30 in view, closed the screen and opened it twice with fresh storage instances. Both openings retained row 30 in 600 rows and reported more rows below. The CPU series remains unchanged.
