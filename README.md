# Afterspark

Find out if your app can recover by itself.

Some outages keep going after their cause is gone. A ten-second hiccup makes every client retry, the retries overload the server, and it never comes back. Researchers call this a metastable failure. Afterspark gives a test copy of your app a short shock, removes it, and measures whether the app recovers.

Status: just started. Nothing here runs yet; see [PLAN.md](PLAN.md) for what is being built and in what order.

## How it will work

```text
afterspark test --url http://localhost:8080 --load 60 --shock 10s
```

1. Send steady traffic that keeps arriving even when the app slows down, as real users do.
2. Slow down one of the app's dependencies for a few seconds, then stop.
3. Report whether the app recovered or stayed stuck. If it is stuck, cut the traffic to see whether that frees it, which separates this failure from an ordinary crash.

Run it only against a test copy of an app you own. It is meant to push that app into an outage.

## License

Apache-2.0
