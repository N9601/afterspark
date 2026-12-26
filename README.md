# Afterspark

[![CI](https://github.com/N9601/afterspark/actions/workflows/ci.yml/badge.svg)](https://github.com/N9601/afterspark/actions/workflows/ci.yml)

Find out if your app can recover by itself.

Some outages keep going after their cause is gone. A ten-second hiccup makes every client retry, the retries overload the server, and it never comes back. Researchers call this a metastable failure. Afterspark gives a test copy of your app a short shock, removes it, and measures whether the app recovers. It can also find the load at which it no longer does.

It tests the real running app, not a model of it, and needs no change to the app's code.

![A report page: the tipping point is between 50 and 55 requests a second, with every trial drawn second by second](docs/report.png)

The page above is a real run on the bundled practice app that gets stuck. In the terminal, a single test looks like this:

```text
  Share of requests that worked, one bar a second

  warm-up          6/s  ██████
  normal          60/s  ██████
  shock           60/s  ▁▁▁▁▁
  after           60/s  ▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁
  traffic cut      6/s  ▁▁▁▁▃██████
  traffic back    60/s  ████

   STUCK   The outage outlived its cause

  At 60 requests a second, the app stayed down after the shock was over. It
  came back only when the traffic was cut, so its own load was holding it
  down.
```

Status: early, but it works on the bundled practice apps and on real software (see [Results](#results)). [PLAN.md](PLAN.md) lists what comes next.

> Use it only on a test copy of an app you own. It is meant to push that app into an outage.

## Results

Each test slows a dependency down for 5 seconds, then lets it go.

| App | What happened |
|-----|---------------|
| [Caddy](examples/caddy), a web server | With 3 retries it gets stuck above about 52 requests a second, though the service behind it can take 200. With none it always recovers. |
| [A small app on MySQL](examples/mysql) | With 4 tries per query it gets stuck at about a quarter of what MySQL can handle. With 1 it always recovers. |
| [Gogs](examples/gogs), a Git service | Recovers, but slowly: near its limit, 5 seconds of trouble became more than a minute of outage. A [small fix](examples/gogs#a-fix-for-gogs-014) that cancels abandoned queries removes the delay. If the database is gone instead of slow, it recovers at once. |
| [Gitea](examples/gitea), which began as a copy of Gogs | Recovers almost at once. It cancels abandoned queries. But by default it can open more connections than MySQL accepts, and then pages fail with no shock at all. One setting avoids that. |

## Try it

With Go 1.25 or newer:

```bash
go run github.com/N9601/afterspark/cmd/afterspark@latest demo
```

It starts two small shops that differ only in how they retry, slows both databases for 5 seconds, and shows that one recovers and the other does not. It takes about 40 seconds and needs nothing else.

To install it, run `go install github.com/N9601/afterspark/cmd/afterspark@latest`, or download it for Linux, macOS or Windows from [Releases](https://github.com/N9601/afterspark/releases).

## Use it on your app

1. Pick something your app depends on over TCP, such as its database or another service. Afterspark never looks inside the data, so the protocol does not matter, but it cannot slow down a connection your app makes over UDP or a Unix socket.
2. Point your test copy at `localhost:7001` instead of the real address. Afterspark listens there and passes everything on.
3. Run `afterspark test` at the busiest traffic you expect, or `afterspark find` to search for the limit.

```bash
afterspark find --url http://localhost:8080 --dependency localhost:5432 --min 10 --max 500
```

Set `--timeout` to the longest wait your users would accept: a slower reply counts as failed.

## Send real traffic

This is new since v0.3.0, so until the next release run it with `go run github.com/N9601/afterspark/cmd/afterspark@main`.

By default every request is a GET to `--url`. Real users log in, search and buy, and those cost an app very different amounts of work. List the requests in a JSON file and pass it with `--requests`:

```json
[
  {"path": "/", "weight": 8},
  {"path": "/search?q=lamp", "weight": 3},
  {
    "method": "POST",
    "path": "/orders",
    "headers": {"Authorization": "Bearer ${SHOP_TOKEN}"},
    "body": {"item": "lamp", "count": 1},
    "weight": 1
  }
]
```

```bash
afterspark test --url http://localhost:8080 --requests requests.json --dependency localhost:5432 --load 120
```

- `weight` is how often a request is sent compared with the others. It is 1 if you leave it out.
- `${NAME}` is replaced by that environment variable, so tokens stay out of the file. They never appear in the results either.
- A `body` can be text, or JSON as above, which also sets the content type.
- Paths belong to the app at `--url`, so the list cannot send traffic to another address. If the app answers with a redirect, though, that is followed.
- Results use the method and path as a name, without the query. Set `name` if two are the same.

The result then says how each kind of request did:

```text
                                    normal   shock  at end
  GET /about                          100%    100%    100%
  POST /buy                           100%      0%      0%
```

Each kind is also judged by itself. If one page in 25 stays down, 96% of requests still work, but the app has not recovered.

Requests that write are really sent, hundreds of times. That is one more reason to use a test copy.

## Two kinds of shock

| Flag | What the app sees | Like |
|------|-------------------|------|
| `--fault slow` (default) | replies arrive late, by `--delay` | an overloaded database, a bad network |
| `--fault down` | connections break and new ones are refused | a restart or a crash |

Test both, because they can give opposite answers. At 60 requests a second, the practice app that gets stuck recovers at once when its database is gone for 5 seconds. When the same database is slow for 5 seconds, it stays down until the traffic is cut: every query still reaches the database, along with its retries, and the backlog outlives the shock.

## How it decides

1. Send steady traffic that keeps arriving even when the app slows down, as real users do. It never pauses, because a pause of under a second can be enough to free a stuck app.
2. Disturb the dependency for a few seconds, then stop.
3. Wait for at least 95% of requests to work again, and at least half of each kind.
4. If they do not, cut the traffic. An app that comes back now was held down by its own load. One that does not has probably crashed.

| Verdict | Meaning | Exit code |
|---------|---------|-----------|
| recovered | came back by itself | 0 |
| unaffected | the shock did no harm; try a longer `--shock` or `--delay` | 0 |
| stuck | came back only when the traffic was cut: a metastable failure | 1 |
| broken | stayed down even then | 1 |
| overloaded | cannot handle this traffic even without a shock | 3 |
| inconclusive | this computer could not run the test properly | 3 |

An error, such as a wrong address, exits with 2. `find` exits with 1 if you pass `--need` and the app does not always recover at that load.

## Run it before each release

The repo is also a GitHub Action. It fails the job if the app gets stuck. Start your app first, set up to reach its dependency through `localhost:7001`:

```yaml
- uses: N9601/afterspark@v0.3.0
  with:
    url: http://localhost:8080
    dependency: localhost:5432
    load: "60"
```

## Share the result

Add `--report result.html` to `test` or `find` to get a page like the one at the top. It is a single file that works offline ([example](https://n9601.github.io/afterspark/example.html)). It leaves out any password or query in the app's address, but it does show the address itself and the dependency's.

For other tools, `--json` prints the full result and `--metrics file.prom` writes it as Prometheus metrics.

## Limits

- It shocks one dependency, in two ways. An app that recovers from both can still get stuck after another kind of fault.
- With `--fault down` only the connections go away. The dependency itself keeps running, so a real restart can be harder on an app, for example because the database's cache starts empty.
- Every request is sent as written. Afterspark cannot use the reply to one in the next, so it cannot follow a login that hands out a new token each time.
- "Stuck" means still down after `--wait` (30 seconds unless you change it). A very slow recovery can look the same; Afterspark says so if the app was still improving.
- Near the tipping point the same load can go either way. `find` repeats each side 3 times, which still leaves room for chance; raise `--repeat` for a firmer answer.
- Closing many connections can use up a computer's network ports, mostly on Windows. Afterspark notices when its own connections fail this way and gives no verdict. Run several tests one after another, or on Linux.

## The practice apps

Both ask the same small database, which answers 200 queries a second, one question per request. They differ only in how they retry.

| App | Retries | Tipping point |
|-----|---------|---------------|
| stuck | up to 4 attempts, every time | 200 / 4 = 50 requests a second |
| fixed (`--fixed`) | about 1 for every 10 requests at most | 200 / 1.1 = about 180, close to the most it can handle |

When every query is timing out, the stuck app turns 60 requests into 240 queries, more than the database can answer, so it never catches up. Knowing the answers in advance is what makes these apps useful for checking Afterspark itself.

`afterspark demo` runs both. To run one by itself, for example to try the flags, start it in one terminal:

```bash
go run ./cmd/practice --db-via localhost:7001
```

And shock it from another:

```bash
go run ./cmd/afterspark test --url http://localhost:8080 --dependency localhost:7000 --load 60
```

## Background

- Bronson et al., "Metastable Failures in Distributed Systems", HotOS 2021
- Huang et al., "Metastable Failures in the Wild", OSDI 2022

## License

Apache-2.0
