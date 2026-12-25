// Command mysql is a small web app with a real MySQL database behind it. Each
// request adds up one customer's orders. The table has no index on the customer,
// a common mistake, so every query reads all of it.
package main

import (
	"context"
	"database/sql"
	"flag"
	"fmt"
	"log"
	"math/rand/v2"
	"net/http"
	"time"

	_ "github.com/go-sql-driver/mysql"
)

const customers = 1000

func main() {
	listen := flag.String("listen", "localhost:8080", "address to listen on")
	dsn := flag.String("dsn", "root@tcp(localhost:3306)/afterspark", "how to reach MySQL")
	setup := flag.Int("setup", 0, "create the orders table with this many rows, then exit")
	attempts := flag.Int("attempts", 4, "how many times to try each query")
	timeout := flag.Duration("timeout", 300*time.Millisecond, "how long to wait for each try")
	conns := flag.Int("conns", 100, "most connections to MySQL at once")
	flag.Parse()

	db, err := sql.Open("mysql", *dsn)
	if err != nil {
		log.Fatal(err)
	}
	db.SetMaxOpenConns(*conns)
	db.SetMaxIdleConns(*conns)

	if *setup > 0 {
		if err := create(db, *setup); err != nil {
			log.Fatal(err)
		}
		return
	}

	log.Fatal(http.ListenAndServe(*listen, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var total float64
		var err error
		for range *attempts {
			if total, err = spent(db, 1+rand.IntN(customers), *timeout); err == nil {
				fmt.Fprintf(w, "%.2f\n", total)
				return
			}
		}
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
	})))
}

func spent(db *sql.DB, customer int, timeout time.Duration) (float64, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	var total float64
	err := db.QueryRowContext(ctx, "SELECT COALESCE(SUM(price), 0) FROM orders WHERE customer = ?", customer).Scan(&total)
	return total, err
}

func create(db *sql.DB, rows int) error {
	for _, q := range []string{
		"CREATE TABLE orders (id INT PRIMARY KEY AUTO_INCREMENT, customer INT NOT NULL, price DECIMAL(8,2) NOT NULL)",
		fmt.Sprintf("SET SESSION cte_max_recursion_depth = %d", rows),
		fmt.Sprintf(`INSERT INTO orders (customer, price)
			WITH RECURSIVE n (i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < %d)
			SELECT 1 + i %% %d, 5 + i %% 95 FROM n`, rows, customers),
	} {
		db.SetMaxOpenConns(1) // the session setting must reach the next query
		if _, err := db.Exec(q); err != nil {
			return err
		}
	}
	return nil
}
