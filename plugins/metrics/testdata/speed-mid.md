# Speed

**16 days of use so far.** You can compare the times below. A trend needs at least 31 days of use.

Jan 5–7 against Dec 29 – Jan 4, on this Mac under heavy load.

## App start

Clubmate compares the last 30 starts with the 30 before them, so each row needs 60.

| Start | Median | Starts |
| --- | ---: | ---: |
| Quick · window | 470 ms | 23 / 60 |
| Quick · content | 770 ms | 21 / 60 |
| After update · window | 1.5 s | 13 / 60 |
| After update · content | 2.4 s | 13 / 60 |
| Full · window | 980 ms | 2 / 60 |
| Full · content | 1.8 s | 2 / 60 |

Quick: Clubmate’s background service was already running. After update means the first launch of a version. A full start also launches the background service. Terminal and Neovim launches only record the window time.

## Sessions and input

Loaded means the data was ready. Frame measures time until the screen appears. Content measures time until the data arrives. Uses shows the count for the later period.

Jan 5–7 against Dec 29 – Jan 4:

| Action | Before | Now | Uses |
| --- | ---: | ---: | ---: |
| Click or key | 7 ms | 6 ms | 17k |
| Typing | 5 ms | 5 ms | 32k |
| Command palette | 21 ms | 17 ms | 82 |
| Session · loaded | 90 ms | 79 ms | 222 |
| Session · content | 169 ms | 122 ms | 66 |
| Session · frame | 39 ms | 34 ms | 83 |
| New session · content | 125 ms | 111 ms | 58 |
| New session · frame | 15 ms | 12 ms | 67 |
| Workspace · loaded | 48 ms | 41 ms | 96 |

## Screens

Jan 5–7 against Dec 29 – Jan 4:

| Screen | Before | Now | Uses |
| --- | ---: | ---: | ---: |
| Agents · loaded | 61 ms | 57 ms | 164 |
| Factory · loaded | 40 ms | 37 ms | 77 |
| Neovim · frame | 35 ms | 34 ms | 61 |

Too few recent samples to compare. Totals for 16 days:

| Screen | Median | Uses |
| --- | ---: | ---: |
| Agents · content | 147 ms | 176 |
| Agents · frame | 34 ms | 156 |
| Factory · content | 187 ms | 99 |
| Factory · frame | 26 ms | 103 |
| Backlog · loaded | 33 ms | 208 |
| Backlog · content | 130 ms | 51 |
| Backlog · frame | 18 ms | 53 |
| Wiki · loaded | 31 ms | 108 |
| Terminals · frame | 18 ms | 169 |

## Week by week

Medians of whole weeks. App start: from launch to content, first start after an update. Loaded and Content: session switches. A dash means no such start.

| Week to | App start | Loaded | Content |
| --- | ---: | ---: | ---: |
| Jan 7 | 2.3 s | 83 ms | 141 ms |
| Dec 31 | 2.4 s | 85 ms | 160 ms |

## Freezes and waits

In the last 3 days the app froze for 250 ms or longer 1.8 times per 1,000 clicks and keys, in the 7 days before 2.1 times. You left 3 screens before the content arrived. No content took longer than 60 s.

## Other Macs

Fewer than 5 Macs send enough data to compare.

## Slowest 5%

1 in 20 took longer than this. Jan 5–7 against Dec 29 – Jan 4:

| Action | Before | Now |
| --- | ---: | ---: |
| Click or key | 18 ms | 16 ms |
| Typing | 11 ms | 10 ms |
| Session · loaded | 181 ms | 152 ms |

## When Clubmate names a change

A change must reach 20% and 10 ms and be at least five times the usual variation on this Mac. App starts use two groups of 30 instead.

The last three days of use can include time before a fix. After 30 days, a change leaves the summary and stays in History. Only measured improvements count as a recovery.
