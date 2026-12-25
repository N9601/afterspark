# MySQL: a slow query, a few retries, and an outage that stays

A small web app with a real MySQL 8 behind it. Each request adds up one customer's orders. The table has no index on the customer, a common mistake, so each query reads all 100,000 rows and takes about 16 ms. On two processor cores, MySQL answers about 110 to 120 of these a second.

The app gives up on a query after 300 ms. After a 5-second slowdown of MySQL's replies:

| Tries per request | Calculated tipping point | Measured by Afterspark |
|-------------------|--------------------------|------------------------|
| 4 | 28 to 31 requests a second | between 25 and 30 |
| 2 | 56 to 61 requests a second | between 55 and 75, gradual |
| 1 | none | none up to 110, the highest tried |

The calculation is MySQL's speed divided by the number of tries. When the app gives up on a query, MySQL does not notice and keeps working on it, so every try costs a full query. With 4 tries, the app gets stuck at about a quarter of the traffic MySQL can handle.

"Gradual" means the same traffic sometimes recovered and sometimes did not. With 2 tries it recovered in all 3 trials at 55 and in none at 75, with a mix in between. A real database is less predictable than the bundled practice app.

## MySQL's connection limit hides the problem

Those results are with `--max-connections=1000`. With MySQL's default of 151, the app with 4 tries no longer had a clear tipping point: it always recovered at 25, never at 60, and anything could happen in between.

Abandoned queries keep their connections, so they fill the limit. MySQL then refuses new connections at once, which costs it almost nothing and gives it time to catch up. In one trial at 55 requests a second it refused 202 connections and the app recovered. At 30 it refused none.

So raising the connection limit, a usual reaction to "Too many connections", can turn an outage that ends into one that does not.

## Repeat it

Measured on 25 December 2026 with MySQL 8.0.46 on Linux (WSL 2). Each side of an answer had 3 trials, so treat the edges as approximate. Other computers will give other numbers, because they depend on how fast MySQL runs.

Start a MySQL of your own for this, limited to two cores and with an empty database called `afterspark`. Then, from this folder:

```bash
DSN='user:password@tcp(localhost:3306)/afterspark'
go run . --dsn "$DSN" --setup 100000

DSN='user:password@tcp(localhost:7001)/afterspark'
go run . --dsn "$DSN" --attempts 4
```

And from the main folder, in a second terminal:

```bash
go run ./cmd/afterspark find --url http://localhost:8080 --dependency localhost:3306 \
  --min 10 --max 110 --shock 5s --before 3s --window 2s --wait 15s --drain 60s
```

It takes 3 to 9 minutes.
