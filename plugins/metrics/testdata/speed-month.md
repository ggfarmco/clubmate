# Speed

**The slowest clicks and keystrokes took longer.** On Feb 20–22, 1 in 20 took over 37 ms, up from 18 ms on Jan 17–23. The median stayed at 7 ms.

Measured on this Mac under heavy load.

## App start

The last 30 starts compared with the previous 30. On a quick start, Clubmate’s background service was already running.

| Start | Before | Now |
| --- | ---: | ---: |
| Quick · window | 420 ms | 430 ms |
| Quick · content | 670 ms | 720 ms |

Each row below needs 60 starts for a comparison.

| Start | Median | Starts |
| --- | ---: | ---: |
| After update · window | 1.5 s | 52 / 60 |
| After update · content | 2.5 s | 44 / 60 |
| Full · window | 980 ms | 9 / 60 |
| Full · content | 1.8 s | 9 / 60 |

After update means the first launch of a version. A full start also launches the background service. Terminal and Neovim launches only record the window time.

## Clicks and keys

One in 20 clicks or keystrokes took longer than the time in the third column.

| Dates | Median | Slowest 5% | Uses |
| --- | ---: | ---: | ---: |
| Feb 20–22 | 8 ms | 37 ms | 12k |
| Feb 13–19 | 7 ms | 39 ms | 33k |
| Feb 6–12 | 7 ms | 34 ms | 34k |
| Jan 30 – Feb 5 | 7 ms | 25 ms | 33k |
| Jan 24–29 | 7 ms | 18 ms | 31k |
| Jan 17–23 | 7 ms | 18 ms | 33k |

## Sessions and input

Loaded means the data was ready. Frame measures time until the screen appears. Content measures time until the data arrives. Uses shows the count for the later period.

Feb 20–22 against Feb 13–19:

| Action | Before | Now | Uses |
| --- | ---: | ---: | ---: |
| Click or key | 7 ms | 8 ms | 12k |
| Typing | 5 ms | 5 ms | 18k |
| Command palette | 20 ms | 19 ms | 68 |
| Session · loaded | 82 ms | 81 ms | 145 |
| Session · content | 168 ms | 178 ms | 61 |
| Session · frame | 40 ms | 39 ms | 56 |
| New session · frame | 14 ms | 13 ms | 51 |
| Workspace · loaded | 45 ms | 55 ms | 57 |

Less frequent actions, Feb 9–22 against Jan 26 – Feb 8:

| Action | Before | Now | Uses |
| --- | ---: | ---: | ---: |
| New session · content | 122 ms | 121 ms | 271 |

## Screens

Feb 20–22 against Feb 13–19:

| Screen | Before | Now | Uses |
| --- | ---: | ---: | ---: |
| Agents · loaded | 57 ms | 62 ms | 109 |
| Factory · loaded | 42 ms | 41 ms | 56 |

Less frequent screens, Feb 9–22 against Jan 26 – Feb 8:

| Screen | Before | Now | Uses |
| --- | ---: | ---: | ---: |
| Agents · content | 137 ms | 154 ms | 146 |
| Agents · frame | 36 ms | 34 ms | 153 |
| Factory · content | 184 ms | 184 ms | 77 |
| Factory · frame | 24 ms | 26 ms | 83 |
| Neovim · frame | 36 ms | 35 ms | 257 |
| Backlog · loaded | 33 ms | 33 ms | 173 |
| Wiki · loaded | 31 ms | 27 ms | 92 |
| Terminals · frame | 18 ms | 17 ms | 132 |

Too few recent samples to compare. Totals for 62 days:

| Screen | Median | Uses |
| --- | ---: | ---: |
| Backlog · content | 120 ms | 194 |
| Backlog · frame | 20 ms | 194 |
| Wiki · content | 106 ms | 94 |
| Wiki · frame | 18 ms | 95 |
| Cron · loaded | 24 ms | 135 |
| Triggers · loaded | 22 ms | 87 |
| Processes · loaded | 26 ms | 90 |

## Week by week

Medians of whole weeks. App start: from launch to content, first start after an update. Loaded and Content: session switches. A dash means no such start.

| Week to | App start | Loaded | Content |
| --- | ---: | ---: | ---: |
| Feb 22 | 2.4 s | 81 ms | 178 ms |
| Feb 15 | 2.5 s | 81 ms | 164 ms |
| Feb 8 | 2.1 s | 85 ms | 153 ms |
| Feb 1 | 2.6 s | 85 ms | 169 ms |
| Jan 25 | 2.5 s | 82 ms | 171 ms |
| Jan 18 | 3.0 s | 85 ms | 162 ms |
| Jan 11 | 2.3 s | 84 ms | 147 ms |
| Jan 4 | 2.7 s | 90 ms | 169 ms |

## Freezes and waits

In the last 3 days the app froze for 250 ms or longer 1.9 times per 1,000 clicks and keys, in the 7 days before 2.0 times. You left 2 screens before the content arrived. No content took longer than 60 s.

## Other Macs

Fewer than 5 Macs send enough data to compare.

## Slowest 5%

1 in 20 took longer than this. Feb 20–22 against Feb 13–19:

| Action | Before | Now |
| --- | ---: | ---: |
| Click or key | 39 ms | 37 ms |
| Typing | 11 ms | 11 ms |

## When Clubmate names a change

A change must reach 20% and 10 ms and be at least five times the usual variation on this Mac. App starts use two groups of 30 instead.

The last three days of use can include time before a fix. After 30 days, a change leaves the summary and stays in History. Only measured improvements count as a recovery.
