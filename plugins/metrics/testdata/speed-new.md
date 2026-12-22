# Speed

**Opening a new session was slower.** 12 ms → 39 ms (Feb 3–7). First seen on Jan 27.

**Loading a session’s content returned to normal.** 198 ms → 159 ms (Feb 5–7).

Medians on this Mac under heavy load. Session times cover three to five days of use.

## App start

The last 30 starts compared with the previous 30. On a quick start, Clubmate’s background service was already running.

| Start | Before | Now |
| --- | ---: | ---: |
| Quick · window | 440 ms | 430 ms |
| Quick · content | 750 ms | 720 ms |

Each row below needs 60 starts for a comparison.

| Start | Median | Starts |
| --- | ---: | ---: |
| After update · window | 1.5 s | 39 / 60 |
| After update · content | 2.5 s | 31 / 60 |
| Full · window | 950 ms | 7 / 60 |
| Full · content | 1.7 s | 7 / 60 |

After update means the first launch of a version. A full start also launches the background service. Terminal and Neovim launches only record the window time.

## New sessions

No single version is clear enough to name. The cause is unknown.

| Version | Dates | Median | Uses |
| --- | ---: | ---: | ---: |
| Now | Feb 3–7 | 39 ms | 59 |
| Before | Jan 20–26 | 12 ms | 81 |

## Session content

No single version is clear enough to name. The cause is unknown.

| Version | Dates | Median | Uses |
| --- | ---: | ---: | ---: |
| Now | Feb 5–7 | 159 ms | 54 |
| While slow | Jan 26–31 | 198 ms | 143 |
| Before | Jan 19–25 | 148 ms | 157 |

## Sessions and input

Loaded means the data was ready. Frame measures time until the screen appears. Content measures time until the data arrives. Uses shows the count for the later period. Session jump: a session opened with a shortcut; its time includes the answer of Clubmate’s background service.

Feb 5–7 against Jan 29 – Feb 4:

| Action | Before | Now | Uses |
| --- | ---: | ---: | ---: |
| Click or key | 7 ms | 7 ms | 11k |
| Typing | 5 ms | 5 ms | 20k |
| Command palette | 20 ms | 18 ms | 57 |
| Session · loaded | 84 ms | 83 ms | 147 |
| Session · frame | 37 ms | 35 ms | 54 |
| Session jump · frame | 73 ms | 73 ms | 90 |
| Workspace · loaded | 48 ms | 48 ms | 57 |

Less frequent actions, Jan 25 – Feb 7 against Jan 11–24:

| Action | Before | Now | Uses |
| --- | ---: | ---: | ---: |
| New session · content | 119 ms | 130 ms | 271 |

## Screens

Feb 5–7 against Jan 29 – Feb 4:

| Screen | Before | Now | Uses |
| --- | ---: | ---: | ---: |
| Agents · loaded | 60 ms | 62 ms | 116 |
| Factory · loaded | 43 ms | 37 ms | 63 |

Less frequent screens, Jan 25 – Feb 7 against Jan 11–24:

| Screen | Before | Now | Uses |
| --- | ---: | ---: | ---: |
| Agents · content | 149 ms | 160 ms | 144 |
| Agents · frame | 33 ms | 36 ms | 156 |
| Factory · content | 184 ms | 187 ms | 86 |
| Factory · frame | 24 ms | 24 ms | 85 |
| Neovim · frame | 36 ms | 37 ms | 256 |
| Backlog · loaded | 33 ms | 32 ms | 178 |
| Wiki · loaded | 29 ms | 29 ms | 92 |
| Terminals · frame | 18 ms | 18 ms | 155 |

Too few recent samples to compare. Totals for 47 days:

| Screen | Median | Uses |
| --- | ---: | ---: |
| Backlog · content | 120 ms | 142 |
| Backlog · frame | 20 ms | 147 |
| Wiki · content | 115 ms | 78 |
| Wiki · frame | 18 ms | 76 |
| Cron · loaded | 26 ms | 98 |
| Triggers · loaded | 22 ms | 67 |
| Processes · loaded | 28 ms | 70 |

## Week by week

Medians of whole weeks. App start: from launch to content, first start after an update. Loaded and Content: session switches. A dash means no such start.

| Week to | App start | Loaded | Content |
| --- | ---: | ---: | ---: |
| Feb 7 | 2.2 s | 85 ms | 154 ms |
| Jan 31 | 2.7 s | 83 ms | 193 ms |
| Jan 24 | 2.0 s | 79 ms | 152 ms |
| Jan 17 | 2.7 s | 84 ms | 157 ms |
| Jan 10 | 2.3 s | 85 ms | 157 ms |
| Jan 3 | 2.7 s | 87 ms | 179 ms |

## Freezes and waits

In the last 3 days the app froze for 250 ms or longer 2.4 times per 1,000 clicks and keys, in the 7 days before 2.3 times. You left no screens before the content arrived. No content took longer than 60 s.

## Other Macs

Fewer than 5 Macs send enough data to compare.

## Slowest 5%

1 in 20 took longer than this. Feb 5–7 against Jan 29 – Feb 4:

| Action | Before | Now |
| --- | ---: | ---: |
| Click or key | 17 ms | 16 ms |
| Typing | 11 ms | 10 ms |

## When Clubmate names a change

A change must reach 20% and 10 ms and be at least five times the usual variation on this Mac. App starts use two groups of 30 instead.

The last three days of use can include time before a fix. After 30 days, a change leaves the summary and stays in History. Only measured improvements count as a recovery.
