# Speed

**2 days of use so far.** The first comparison needs 10 days. A trend needs at least 31 days.

## App start

Clubmate compares the last 30 starts with the 30 before them, so each row needs 60.

| Start | Median | Starts |
| --- | ---: | ---: |
| Quick · window | 490 ms | 3 / 60 |
| Quick · content | 810 ms | 3 / 60 |
| After update · window | 1.8 s | 1 / 60 |
| After update · content | 3.0 s | 1 / 60 |

Quick: Clubmate’s background service was already running. After update means the first launch of a version. A full start also launches the background service. Terminal and Neovim launches only record the window time.

## Sessions and input

Loaded means the data was ready. Frame measures time until the screen appears. Content measures time until the data arrives.

Both days:

| Action | Median | Uses |
| --- | ---: | ---: |
| Click or key | 7 ms | 10k |
| Typing | 5 ms | 16k |
| Command palette | 17 ms | 73 |
| Session · loaded | 79 ms | 169 |
| Session · content | 148 ms | 54 |
| Session · frame | 36 ms | 50 |
| Workspace · loaded | 45 ms | 59 |

## Screens

Both days:

| Screen | Median | Uses |
| --- | ---: | ---: |
| Agents · loaded | 57 ms | 96 |
| Factory · loaded | 42 ms | 53 |
| Neovim · frame | 32 ms | 51 |

## Freezes and waits

In the last 2 days the app froze for 250 ms or longer 2.4 times per 1,000 clicks and keys. You left no screens before the content arrived. No content took longer than 60 s.

## Other Macs

Fewer than 5 Macs send enough data to compare.

## When Clubmate names a change

A change must reach 20% and 10 ms and be at least five times the usual variation on this Mac. App starts use two groups of 30 instead.

The last three days of use can include time before a fix. After 30 days, a change leaves the summary and stays in History. Only measured improvements count as a recovery.
