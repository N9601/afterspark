# Afterspark

Find out if your app can recover by itself.

Some outages keep going after their cause is gone. A ten-second hiccup makes every client retry, the retries overload the server, and it never comes back. Researchers call this a metastable failure. Afterspark gives a test copy of your app a short shock, removes it, and measures whether the app recovers.

Status: early. The shock and two practice apps work. The traffic and the verdict, and so the `afterspark test` command, are not written yet; see [PLAN.md](PLAN.md).

## How it will work

```text
afterspark test --url http://localhost:8080 --load 60 --dependency localhost:7000 --shock 10s
```

1. Send steady traffic that keeps arriving even when the app slows down, as real users do.
2. Slow down one of the app's dependencies, such as its database, for a few seconds, then stop. The app reaches it through a small proxy, so its code does not change, only the address it connects to.
3. Report whether the app recovered or stayed stuck. If it is stuck, cut the traffic to see whether that frees it, which separates this failure from an ordinary crash.

Run it only against a test copy of an app you own. It is meant to push that app into an outage.

## What works today

You need Go 1.25 or newer. Start a practice app that reaches its database through the proxy, then start the proxy in a second terminal:

```bash
go run ./cmd/practice --db-via localhost:7001
go run ./cmd/afterspark proxy --listen localhost:7001 --to localhost:7000
```

Press Enter in the second terminal to start a shock. The app only gets stuck if it is under steady traffic, which is the next part to be built.

### The practice apps

Both ask the same small database, which answers 200 queries a second, one question per request. They differ only in how they retry.

| App | Retries | After a shock at 60 requests a second |
|-----|---------|----------------------------------------|
| stuck | up to 4 attempts, every time | stays down until traffic is cut |
| fixed (`--fixed`) | at most about 1 extra query for every 10 requests | recovers |

When every query is timing out, the stuck app turns 60 requests into 240 queries, more than the database can answer, so it never catches up. Its tipping point is 200 / 4 = 50 requests a second. Knowing that in advance is what makes these apps useful for checking Afterspark's own answers.

```bash
go test ./...
```

## License

Apache-2.0
