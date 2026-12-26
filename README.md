# Afterspark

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

Status: early. It works on the bundled practice apps and on real software (see [Results](#results)). The Docker image, Kubernetes example and GitHub Action are written but have not been run on GitHub yet. [PLAN.md](PLAN.md) lists what comes next.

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

You need Go 1.25 or newer. Start the practice app that gets stuck:

```bash
git clone https://github.com/N9601/afterspark && cd afterspark
go run ./cmd/practice --db-via localhost:7001
```

In a second terminal, shock it once:

```bash
go run ./cmd/afterspark test --url http://localhost:8080 --dependency localhost:7000 --load 60
```

Then start the practice app again with `--fixed` and compare.

## Use it on your app

1. Pick something your app depends on over TCP, such as its database or another service. Afterspark never looks inside the data, so the protocol does not matter, but it cannot slow down a connection your app makes over UDP or a Unix socket.
2. Point your test copy at `localhost:7001` instead of the real address. Afterspark listens there and passes everything on.
3. Run `afterspark test` at the busiest traffic you expect, or `afterspark find` to search for the limit.

```bash
afterspark find --url http://localhost:8080 --dependency localhost:5432 --min 10 --max 500
```

Set `--timeout` to the longest wait your users would accept: a slower reply counts as failed.

## Two kinds of shock

| Flag | What the app sees | Like |
|------|-------------------|------|
| `--fault slow` (default) | replies arrive late, by `--delay` | an overloaded database, a bad network |
| `--fault down` | connections break and new ones are refused | a restart or a crash |

Test both, because they can give opposite answers. At 60 requests a second, the practice app that gets stuck recovers at once when its database is gone for 5 seconds. When the same database is slow for 5 seconds, it stays down until the traffic is cut: every query still reaches the database, along with its retries, and the backlog outlives the shock.

## How it decides

1. Send steady traffic that keeps arriving even when the app slows down, as real users do. It never pauses, because a pause of under a second can be enough to free a stuck app.
2. Disturb the dependency for a few seconds, then stop.
3. Wait for at least 95% of requests to work again.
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
- uses: N9601/afterspark@main
  with:
    url: http://localhost:8080
    dependency: localhost:5432
    load: "60"
```

## Share the result

Add `--report result.html` to `test` or `find` to get a page like the one at the top. It is a single file that works offline ([example](docs/example.html), to download and open). It leaves out any password or query in the app's address, but it does show the address itself and the dependency's.

For other tools, `--json` prints the full result and `--metrics file.prom` writes it as Prometheus metrics.

## Limits

- It shocks one dependency, in two ways. An app that recovers from both can still get stuck after another kind of fault.
- With `--fault down` only the connections go away. The dependency itself keeps running, so a real restart can be harder on an app, for example because the database's cache starts empty.
- All traffic goes to one URL with GET.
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

```bash
go test ./...
```

## Background

- Bronson et al., "Metastable Failures in Distributed Systems", HotOS 2021
- Huang et al., "Metastable Failures in the Wild", OSDI 2022

## License

Apache-2.0
