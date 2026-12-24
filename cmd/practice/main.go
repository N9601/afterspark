// Command practice runs one of the two practice apps and its database.
package main

import (
	"flag"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/N9601/afterspark/internal/practice"
)

func main() {
	listen := flag.String("listen", "localhost:8080", "address the app listens on")
	dbAddr := flag.String("db", "localhost:7000", "address the database listens on")
	via := flag.String("db-via", "", "address the app uses to reach the database, such as a proxy (default: the database itself)")
	fixed := flag.Bool("fixed", false, "run the fixed app instead of the one that gets stuck")
	flag.Parse()

	db, err := practice.StartDatabase(*dbAddr)
	if err != nil {
		log.Fatal(err)
	}
	if *via == "" {
		*via = db.Addr()
	}
	name, shop := "stuck", practice.NewStuckShop(*via)
	if *fixed {
		name, shop = "fixed", practice.NewFixedShop(*via)
	}
	fmt.Printf("practice app (%s) on http://%s, database on %s, reached through %s\n", name, *listen, db.Addr(), *via)

	go func() {
		for range time.Tick(time.Second) {
			fmt.Printf("queries waiting: %d\n", db.Backlog())
		}
	}()
	log.Fatal(http.ListenAndServe(*listen, shop))
}
