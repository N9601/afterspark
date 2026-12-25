# Caddy: one retry setting decides whether an outage ends

[Caddy](https://caddyserver.com) is a widely used open source web server. Here it sits in front of a slow service and gives up on any reply that takes over 200 ms. Its `lb_retries` setting says how many more times it then tries.

After a 5-second slowdown of the service:

| `lb_retries` | Calculated tipping point | Measured by Afterspark |
|--------------|--------------------------|------------------------|
| 3 | 52 requests a second | between 52 and 55 |
| 1 | 104 requests a second | between 102 and 105 |
| 0 | none | none up to 180, the highest tried |

The service can answer 200 requests a second in every case. With 3 retries, Caddy copes with 80 requests a second on a normal day, but one 5-second hiccup takes it down until the traffic is cut.

This is not a bug in Caddy, which does what it is told, and retries are off unless you turn them on. The service here is also made to be fragile: it keeps working on requests that Caddy has given up on, as many real services do.

## Where the calculated numbers come from

Once every reply is late, each visitor's request reaches the service `1 + lb_retries` times. The service falls behind if that is more than 200 a second. To stay behind, the queue has to pass 200 ms, which is 40 requests, before the 5 seconds are up. So it tips when:

```text
load x (1 + lb_retries) > 200 + 40 / 5 = 208
```

That gives 208 / 4 = 52 and 208 / 2 = 104. With no retries it would need 208 requests a second, which is more than the service can handle anyway.

## Repeat it

Measured on 25 December 2026 with Caddy 2.11.9 on Linux (WSL 2), 3 trials on each side of the answer. Use Linux: on Windows, this many connections can use up the computer's network ports.

```bash
go install github.com/caddyserver/caddy/v2/cmd/caddy@v2.11.9

go run ./examples/caddy/backend &
RETRIES=3 caddy run --config examples/caddy/Caddyfile &

go run ./cmd/afterspark find --url http://localhost:8080 --dependency localhost:7000 \
  --min 20 --max 180 --step 4 --shock 5s --before 2s --window 2s --wait 6s
```

It takes about 5 minutes. Try it again with `RETRIES=1` and `RETRIES=0`.
