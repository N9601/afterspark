# Gitea: back almost at once

[Gitea](https://about.gitea.com) is a popular open source Git service that began as a copy of [Gogs](../gogs). It got the same test as Gogs: the page that lists repositories, MySQL behind it, two processor cores each, and MySQL's replies slowed down for 5 seconds.

Time until healthy again, in three rounds:

| Pages a second | Round 1 | Round 2 | Round 3 |
|----------------|---------|---------|---------|
| 100 | at once | at once | at once |
| 200 | at once | at once | at once |
| 300 | at once | at once | at once |
| 400 | overloaded | 1 s | at once |

"At once" means within a fifth of a second. "Overloaded" means it could not keep up in the seconds before the shock. The likely reason is [below](#too-many-connections).

Gogs needed 8 to 12 seconds at 300, and 80 or more at 400.

## Why

Three explanations were tested by changing one thing at a time.

**MySQL turning work away: no.** By default Gitea opens as many database connections as it likes, and MySQL accepts about 150. In the shocks MySQL refused 91 to 1,775 connections, which sheds load. But with Gitea limited to 30 connections, or MySQL allowing 2,000, nothing was refused and Gitea recovered just as fast (1.1 seconds at worst, over 24 trials).

**Cancelling queries: partly.** Gitea stops a page's queries when the visitor leaves. A copy with that one line changed, and 30 connections, was slower, but only near its limit:

| Pages a second | Cancelling, as released | Not cancelling |
|----------------|-------------------------|----------------|
| 200 | at once, three times | at once, three times |
| 300 | at once, three times | at once, 2 s, at once |
| 400 | at once, three times | 12 s, 17 s, 5 s |

**Something else: yes, not identified.** Even without cancelling, Gitea recovered better than Gogs. In Gogs, [cancelling alone](../gogs#checking-the-cause) removed nearly all of the delay. What else protects Gitea was not found.

## When MySQL is gone, not slow

With `--fault down`, MySQL's connections break and new ones are refused for 5 seconds. In three rounds at 100, 200 and 300 pages a second, Gitea was healthy again at once every time, and needed no restart. At 400 it was healthy at once in one round. In the other two it was overloaded before the shock, for the reason below.

## Too many connections

At 400 pages a second Gitea sometimes fails with no shock at all. By default it opens as many database connections as it likes, and MySQL here accepts 151. A small hiccup makes Gitea open more, MySQL starts refusing them, and pages fail.

This was tested with 22 seconds of steady traffic at 400, in this order:

| Setting | Runs with failed pages | Most connections open |
|---|---|---|
| default | 2 of 6 | 64 to 152 |
| `MAX_OPEN_CONNS = 30` | 0 of 6 | 30 or 31 |
| default again | 3 of 6 | 84 to 152 |

The five runs with failures are exactly the five that reached 152. So on MySQL, set `MAX_OPEN_CONNS` in Gitea's `[database]` section to less than MySQL's `max_connections`. What starts the hiccup was not looked into.

## Close to its limit

Gitea is not immune. To find its limit it was also given a tiny nudge, replies 1 millisecond late for a tenth of a second. At 500 a second it needed 61 seconds to recover in one of three setups. At 550, in two of the three, it was still down after 90 seconds and came back when the traffic was cut. In the third it could not handle 550 at all. These are single trials, right at the edge of what it can do.

## Repeat it

Measured on 25 December 2026 with Gitea 1.26.4 and MySQL 8.0.46 on Linux (WSL 2), with 60 small repositories. A reply slower than 2 seconds counts as failed. The numbers will differ on another computer.

Gitea was built from its released source, with default database settings. The scripts and styles for the browser were left out, with an empty list in their place. They are separate downloads and do not change the database work, but page speed may differ a little from the official build.

1. Create an empty MySQL database `gitea` and a user for it.
2. Set up Gitea with MySQL's own address, and create a user and some repositories.
3. In `app.ini`, set `HOST` under `[database]` to `127.0.0.1:7001`. Run `go run ./cmd/afterspark proxy --to 127.0.0.1:3306 --listen 127.0.0.1:7001`, start Gitea, and stop the proxy once the page loads.
4. Run the test:

```bash
go run ./cmd/afterspark test --url http://127.0.0.1:3000/explore/repos \
  --dependency 127.0.0.1:3306 --listen 127.0.0.1:7001 \
  --load 300 --shock 5s --before 6s --window 2s --wait 90s
```

For the other setups, add `MAX_OPEN_CONNS = 30` under `[database]`, or start MySQL with `--max-connections=2000`. For the copy that does not cancel, change `xormEngine.Context(ctx)` to `xormEngine.Context(context.WithoutCancel(ctx))` in `models/db/context.go`.
