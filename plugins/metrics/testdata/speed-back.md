# Speed

**Switching to a loaded session returned to normal.** 171 ms → 82 ms (Feb 11–13). First seen back at 80 ms in 0.0.238 on Feb 11.

Medians on this Mac under heavy load. Session times cover three days of use.

## App start

The last 30 starts compared with the previous 30. On a quick start, Clubmate’s background service was already running.

| Start | Before | Now |
| --- | ---: | ---: |
| Quick · window | 420 ms | 440 ms |
| Quick · content | 690 ms | 740 ms |

Each row below needs 60 starts for a comparison.

| Start | Median | Starts |
| --- | ---: | ---: |
| After update · window | 1.4 s | 45 / 60 |
| After update · content | 2.5 s | 37 / 60 |
| Full · window | 970 ms | 8 / 60 |
| Full · content | 1.8 s | 8 / 60 |

After update means the first launch of a version. A full start also launches the background service. Terminal and Neovim launches only record the window time.

## Switching sessions

Switches took longer in versions 0.0.223 through 0.0.236. The cause is unknown.

| Version | Dates | Median | Uses |
| --- | ---: | ---: | ---: |
| Now | Feb 11–13 | 82 ms | 189 |
| **0.0.238** | **Feb 11–12** | **80 ms** | 73 |
| While slow | Jan 29 – Feb 10 | 171 ms | 787 |
| Before | Jan 22–28 | 84 ms | 480 |

## Sessions and input

Loaded means the data was ready. Frame measures time until the screen appears. Content measures time until the data arrives. Uses shows the count for the later period.

Feb 11–13 against Feb 4–10:

| Action | Before | Now | Uses |
| --- | ---: | ---: | ---: |
| Click or key | 7 ms | 7 ms | 14k |
| Typing | 5 ms | 5 ms | 23k |
| Command palette | 20 ms | 21 ms | 77 |
| Session · content | 151 ms | 175 ms | 65 |
| Session · frame | 37 ms | 43 ms | 65 |
| New session · content | 112 ms | 140 ms | 54 |
| New session · frame | 13 ms | 14 ms | 54 |
| Workspace · loaded | 47 ms | 48 ms | 81 |

## Screens

Feb 11–13 against Feb 4–10:

| Screen | Before | Now | Uses |
| --- | ---: | ---: | ---: |
| Agents · loaded | 56 ms | 62 ms | 130 |
| Factory · loaded | 40 ms | 47 ms | 74 |

Less frequent screens, Jan 31 – Feb 13 against Jan 17–30:

| Screen | Before | Now | Uses |
| --- | ---: | ---: | ---: |
| Agents · content | 138 ms | 146 ms | 155 |
| Agents · frame | 34 ms | 35 ms | 143 |
| Factory · content | 175 ms | 183 ms | 80 |
| Factory · frame | 23 ms | 26 ms | 90 |
| Neovim · frame | 36 ms | 35 ms | 264 |
| Backlog · loaded | 33 ms | 33 ms | 178 |
| Wiki · loaded | 29 ms | 30 ms | 98 |
| Terminals · frame | 18 ms | 18 ms | 139 |

Too few recent samples to compare. Totals for 53 days:

| Screen | Median | Uses |
| --- | ---: | ---: |
| Backlog · content | 119 ms | 166 |
| Backlog · frame | 19 ms | 166 |
| Wiki · content | 105 ms | 82 |
| Wiki · frame | 18 ms | 81 |
| Cron · loaded | 23 ms | 118 |
| Triggers · loaded | 22 ms | 72 |
| Processes · loaded | 26 ms | 77 |

## Week by week

Medians of whole weeks. App start: from launch to content, first start after an update. Loaded and Content: session switches. A dash means no such start.

| Week to | App start | Loaded | Content |
| --- | ---: | ---: | ---: |
| Feb 13 | 2.2 s | 133 ms | 166 ms |
| Feb 6 | 2.2 s | 174 ms | 158 ms |
| Jan 30 | 2.7 s | 91 ms | 167 ms |
| Jan 23 | 2.0 s | 82 ms | 167 ms |
| Jan 16 | 2.7 s | 88 ms | 170 ms |
| Jan 9 | 2.3 s | 85 ms | 140 ms |
| Jan 2 | 2.7 s | 87 ms | 170 ms |

## Freezes and waits

In the last 3 days the app froze for 250 ms or longer 1.9 times per 1,000 clicks and keys, in the 7 days before 2.0 times. You left 3 screens before the content arrived. No content took longer than 60 s.

## Other Macs

Fewer than 5 Macs send enough data to compare.

## Slowest 5%

1 in 20 took longer than this. Feb 11–13 against Feb 4–10:

| Action | Before | Now |
| --- | ---: | ---: |
| Click or key | 17 ms | 17 ms |
| Typing | 10 ms | 12 ms |

## When Clubmate names a change

A change must reach 20% and 10 ms and be at least five times the usual variation on this Mac. App starts use two groups of 30 instead.

The last three days of use can include time before a fix. After 30 days, a change leaves the summary and stays in History. Only measured improvements count as a recovery.
