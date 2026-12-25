# Gogs: five seconds of trouble, minutes of outage

[Gogs](https://gogs.io) is a popular open source Git service. This is the real app, unchanged, with its default database settings and MySQL behind it. The traffic goes to its page that lists repositories.

With MySQL and Gogs on two processor cores each, Gogs serves that page about 475 times a second at most. After a 5-second slowdown of MySQL's replies:

| Pages a second | Time until healthy again |
|----------------|--------------------------|
| up to 100 | at once |
| 200 | 1 second |
| 300 | 8 to 10 seconds |
| 325 | 18 to 21 seconds |
| 350 | 15 seconds once, over 30 once |
| 375 | 21 seconds once, over 30 in three trials |
| 400 | 23 seconds once, over 30 once, over 90 once |
| 450 | not within 220 seconds, in one trial |

This is one of the trials at 400. Every request worked before the shock:

```text
  before      400/s  ████████
  shock       400/s  ▁▁▁▁▁
  after       400/s  ▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▂▁▂▂▂▂▂▂▂▂▂▂▂▂▂▂▂▂▂▂▂▂▂▂▂▂▂▃▂▃▃▃▃▃▃▃▃▃▄▃▄▃▄▆
  cut          40/s  ████
  restored    400/s  ██████
```

## Slow, not stuck

Up to 400 pages a second, Gogs does recover by itself. It is only slow, and gets much slower as the traffic nears its limit.

It does not retry, so nothing multiplies the traffic. But in the version tested, the page's database queries are not told when a visitor has given up, and by default they have no time limit. So after the shock Gogs first works through thousands of requests nobody is waiting for. The busier it is, the less room is left for catching up.

At 450 it did not come back in the time given. That is too close to its limit to call it stuck: after a rest, with no shock, only 93% of requests worked at that traffic.

This is not a security problem or a fault specific to Gogs. Many web apps behave this way.

## What this changed in Afterspark

With the usual 30-second wait, `find` reported a tipping point between 325 and 375. That was wrong: those apps were still on their way back. Afterspark now says when an app was still improving as its time ran out, and suggests a longer `--wait`.

## Repeat it

Measured on 25 December 2026 with Gogs 0.13.3 and MySQL 8.0.46 on Linux (WSL 2), with 60 small repositories. A reply slower than 2 seconds counts as failed. Most rows rest on 1 to 4 trials, so treat the numbers as rough. They will differ on another computer.

1. Create an empty MySQL database `gogs`, with a user `gogs` whose password is `test`.
2. Install Gogs 0.13.3 and copy [app.ini](app.ini) to `custom/conf/app.ini` in its folder. Set `HOST` to MySQL's own address, start `gogs web`, and create a user and some repositories.
3. Set `HOST` back to `127.0.0.1:7001`. Start the test below, then start `gogs web` again within 30 seconds, because Gogs only starts if it can reach its database.

```bash
go run ./cmd/afterspark test --url http://127.0.0.1:8080/explore/repos \
  --dependency 127.0.0.1:3306 --load 300 --shock 5s --window 2s --wait 90s
```
