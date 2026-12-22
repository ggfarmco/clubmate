# Speed

**Switching to a loaded session was slower.** 84 ms → 185 ms (Jan 31 – Feb 2). First seen in 0.0.223 on Jan 29.

**The app window opened faster.** 650 ms → 430 ms across the last 30 quick starts.

Medians on this Mac under heavy load. Session times cover three days of use.

## App start

The last 30 starts compared with the previous 30. On a quick start, Clubmate’s background service was already running.

| Start | Before | Now |
| --- | ---: | ---: |
| Quick · window | 650 ms | **430 ms** |

Each row below needs 60 starts for a comparison.

| Start | Median | Starts |
| --- | ---: | ---: |
| Quick · content | 720 ms | 54 / 60 |
| After update · window | 1.5 s | 35 / 60 |
| After update · content | 2.5 s | 27 / 60 |
| Full · window | 970 ms | 6 / 60 |
| Full · content | 1.8 s | 6 / 60 |

After update means the first launch of a version. A full start also launches the background service. Terminal and Neovim launches only record the window time.

## Switching sessions

The first jump appears in 0.0.223. The cause is unknown.

| Version | Dates | Median | Uses |
| --- | ---: | ---: | ---: |
| Now | Jan 31 – Feb 2 | 185 ms | 186 |
| **0.0.223** | **Jan 29–30** | **164 ms** | 60 |
| 0.0.222 | Jan 28–29 | 87 ms | 82 |
| Before | Jan 22–28 | 84 ms | 480 |

## Sessions and input

Loaded means the data was ready. Frame measures time until the screen appears. Content measures time until the data arrives. Uses shows the count for the later period.

Jan 31 – Feb 2 against Jan 24–30:

| Action | Before | Now | Uses |
| --- | ---: | ---: | ---: |
| Click or key | 7 ms | 8 ms | 13k |
| Typing | 5 ms | 6 ms | 24k |
| Command palette | 18 ms | 21 ms | 85 |
| Session · content | 167 ms | 167 ms | 67 |
| Session · frame | 38 ms | 40 ms | 80 |
| New session · content | 120 ms | 134 ms | 51 |
| New session · frame | 14 ms | 16 ms | 55 |
| Workspace · loaded | 47 ms | 52 ms | 66 |

## Screens

Jan 31 – Feb 2 against Jan 24–30:

| Screen | Before | Now | Uses |
| --- | ---: | ---: | ---: |
| Agents · loaded | 57 ms | 62 ms | 136 |
| Factory · loaded | 41 ms | 38 ms | 74 |
| Neovim · frame | 36 ms | 37 ms | 59 |

Less frequent screens, Jan 20 – Feb 2 against Jan 6–19:

| Screen | Before | Now | Uses |
| --- | ---: | ---: | ---: |
| Agents · content | 158 ms | 142 ms | 156 |
| Agents · frame | 34 ms | 35 ms | 144 |
| Factory · content | 176 ms | 177 ms | 89 |
| Factory · frame | 23 ms | 24 ms | 86 |
| Backlog · loaded | 32 ms | 34 ms | 167 |
| Wiki · loaded | 31 ms | 29 ms | 89 |
| Terminals · frame | 19 ms | 18 ms | 155 |

Too few recent samples to compare. Totals for 42 days:

| Screen | Median | Uses |
| --- | ---: | ---: |
| Backlog · content | 124 ms | 132 |
| Backlog · frame | 19 ms | 132 |
| Wiki · content | 106 ms | 65 |
| Wiki · frame | 18 ms | 64 |
| Cron · loaded | 23 ms | 95 |
| Triggers · loaded | 21 ms | 57 |
| Processes · loaded | 25 ms | 61 |

## Week by week

Medians of whole weeks. App start: from launch to content, first start after an update. Loaded and Content: session switches. A dash means no such start.

| Week to | App start | Loaded | Content |
| --- | ---: | ---: | ---: |
| Feb 2 | 2.7 s | 140 ms | 176 ms |
| Jan 26 | 2.0 s | 82 ms | 160 ms |
| Jan 19 | — | 84 ms | 162 ms |
| Jan 12 | 2.4 s | 87 ms | 156 ms |
| Jan 5 | 2.5 s | 85 ms | 155 ms |
| Dec 29 | 2.4 s | 82 ms | 153 ms |

## Freezes and waits

Freezes of 250 ms or more stayed at 2.2 per 1,000 clicks and keystrokes over both periods. You left 2 screens before they loaded. No screen timed out at 60 s.

## Other Macs

Fewer than 5 Macs send enough data to compare.

## Slowest 5%

1 in 20 took longer than this. Jan 31 – Feb 2 against Jan 24–30:

| Action | Before | Now |
| --- | ---: | ---: |
| Click or key | 17 ms | 19 ms |
| Typing | 11 ms | 12 ms |

## When Clubmate names a change

A change must reach 20% and 10 ms and be at least five times the usual variation on this Mac. App starts use two groups of 30 instead.

The last three days of use can include time before a fix. After 30 days, a change leaves the summary and stays in History. Only measured improvements count as a recovery.
