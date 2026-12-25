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

It does not retry, so nothing multiplies the traffic. But in the version tested, the page's database queries are not told when a visitor has given up, and by default they have no time limit. So after the shock Gogs first works through requests nobody is waiting for. The busier it is, the less room is left for catching up.

At 400, Afterspark's verdict was "stuck" in two of three trials: down for 90 seconds, then fine as soon as the traffic was cut. That is so close to the limit that a longer wait might have shown a very slow recovery instead.

This is not a fault specific to Gogs. Many web apps behave this way.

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
