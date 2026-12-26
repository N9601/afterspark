# Gogs: five seconds of trouble, a minute or more of outage

[Gogs](https://gogs.io) is a popular open source Git service. This is the real app, unchanged, with its default database settings and MySQL behind it. The traffic goes to its page that lists repositories. MySQL and Gogs had two processor cores each.

MySQL's replies were slowed down for 5 seconds. This is how long Gogs then took to be healthy again, in three rounds:

| Pages a second | Round 1 | Round 2 | Round 3 |
|----------------|---------|---------|---------|
| 100 | at once | at once | at once |
| 200 | 2 s | 2 s | 2 s |
| 300 | 8 s | 11 s | 12 s |
| 350 | 17 s | 27 s | 45 s |
| 400 | 80 s | over 90 s | over 90 s |
| 450 | overloaded | overloaded | overloaded |

"Overloaded" means Gogs could not keep up with that traffic even before the shock.

One trial at 300, from a separate run:

```text
  before      300/s  █████
  shock       300/s  ▁▁▁▁▁
  after       300/s  ▁▁▁▁▂▂▃▄▅▆▇█
```

## Mostly slow, not stuck

Up to 350 pages a second, Gogs always recovered by itself. It just gets much slower at it as the traffic nears its limit.

It does not retry, so nothing multiplies the traffic. The cause is work for visitors who have already left. The page's database queries are not told when a visitor gives up, and by default they have no time limit, so after the shock Gogs first works through requests nobody is waiting for. The busier it is, the less room is left for catching up.

## Checking the cause

[cancel.patch](cancel.patch) is a small change that stops this page's queries when the visitor leaves. The original and the changed Gogs were compared on another day, two rounds each, one after the other:

| | Original | With the patch |
|---|---|---|
| Recovery at 300 | 3 s, 5 s | at once, at once |
| Recovery at 400 | 14 s, 48 s | at once, 2 s |
| Most abandoned requests still open | 1,109 to 1,999 | 1 to 7 |

While it was catching up, the original used all the processor time it was allowed, mostly for visitors who were gone.

This patch is an experiment on one page. The finished fix is [below](#a-fix-for-gogs-014). The original was faster here than in the table above. The computer had been restarted in between, so compare the two columns with each other only.

[Gitea](../gitea), which began as a copy of Gogs, already cancels its queries.

At 400, Afterspark's verdict was "stuck" in two of three trials: down for 90 seconds, then fine as soon as the traffic was cut. That is so close to the limit that a longer wait might have shown a very slow recovery instead.

This is unlikely to be specific to Gogs: any app that keeps working for visitors who have left can behave this way.

## A fix for Gogs 0.14

Everything above is Gogs 0.13.3. On 26 December 2026 the current release, 0.14.4, had the same problem. The code that will become 0.15 does not: its rewritten database layer stops these queries when the visitor leaves. That was read in the code, not measured.

[cancel-0.14.patch](cancel-0.14.patch) fixes the 0.14 line. It covers every page and API call that uses the two affected functions, and adds a test. MySQL was slow for 5 seconds, in two rounds:

| | 0.14.4 | With the fix |
|---|---|---|
| Recovery at 200 | at once, at once | at once, at once |
| Recovery at 300 | 3 s, 3 s | at once, at once |
| Recovery at 400 | 24 s, 5 s | at once, at once |
| Most abandoned requests still open | 653 to 1,593 | 1 to 7 |

"At once" here means Afterspark saw no lasting trouble. Gogs' own tests pass with the fix, using SQLite.

The fix has one cost: each cancelled request writes an error line to Gogs' log, about 700 to 1,700 per trial here.

It was [sent to the Gogs project](https://github.com/gogs/gogs/pull/8749) on 26 December 2026.

## When MySQL is gone, not slow

With `--fault down`, MySQL's connections break and new ones are refused for 5 seconds. On 26 December both kinds of shock were run in the same session, three rounds each:

| Pages a second | MySQL gone | MySQL slow |
|---|---|---|
| 100, 200 | at once, every time | not run |
| 300 | at once, every time | 1 s, 3 s, 4 s |
| 400 | at once, every time | 6 s, 6 s, 11 s |

When MySQL is gone every query fails straight away, so no work piles up. Every page failed during those 5 seconds, but Gogs kept running and needed no restart.

This is the unpatched Gogs. It was faster that day than in the first table, so compare within this table only.

## What these numbers do not settle

Each round was slower than the one before. Before round 1 Gogs handled 500 pages a second without trouble; by round 1's end it could not handle 450. The cause was not looked into. It could be Gogs, MySQL, or the laptop slowing down as it warmed up. So read the table for its shape, not its exact numbers.

## What this changed in Afterspark

A 30-second wait makes a slow recovery look like a lasting outage. Afterspark now says when an app was still improving as its time ran out, and suggests a longer `--wait`.

## Repeat it

Measured on 25 December 2026 with Gogs 0.13.3 and MySQL 8.0.46 on Linux (WSL 2), with 60 small repositories. A reply slower than 2 seconds counts as failed. The numbers will differ on another computer.

1. Create an empty MySQL database `gogs`, with a user `gogs` whose password is `test`.
2. Install Gogs 0.13.3 and copy [app.ini](app.ini) to `custom/conf/app.ini` in its folder. Set `HOST` to MySQL's own address, start `gogs web`, and create a user and some repositories.
3. Set `HOST` back to `127.0.0.1:7001`. Start the test below, then start `gogs web` again within 30 seconds, because Gogs only starts if it can reach its database.

```bash
go run ./cmd/afterspark test --url http://127.0.0.1:8080/explore/repos \
  --dependency 127.0.0.1:3306 --load 300 --shock 5s --before 6s --window 2s --wait 90s
```
