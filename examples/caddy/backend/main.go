// Command backend is a slow web service for Caddy to sit in front of. It answers
// one request at a time, 200 a second, and keeps working on requests the caller
// has given up on, as many real services do.
package main

import (
	"flag"
	"fmt"
	"log"
	"net/http"
	"sync"
	"sync/atomic"
	"time"
)

func main() {
	listen := flag.String("listen", "localhost:7000", "address to listen on")
	each := flag.Duration("each", 5*time.Millisecond, "time to answer one request")
	flag.Parse()

	var mu sync.Mutex
	var free time.Time // when the work already accepted will be finished
	var asked atomic.Int64
	go func() {
		for range time.Tick(time.Second) {
			if n := asked.Swap(0); n > 0 {
				fmt.Printf("%d requests in the last second\n", n)
			}
		}
	}()
	log.Fatal(http.ListenAndServe(*listen, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked.Add(1)
		mu.Lock()
		if now := time.Now(); free.Before(now) {
			free = now
		}
		free = free.Add(*each)
		mine := free
		mu.Unlock()
		time.Sleep(time.Until(mine))
		fmt.Fprintln(w, "ok")
	})))
}
