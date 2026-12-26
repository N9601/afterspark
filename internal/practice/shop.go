package practice

import (
	"fmt"
	"net/http"
	"sync"
	"time"
)

// Shop settings, the same for both apps.
const (
	QueryTimeout = 200 * time.Millisecond
	MaxAttempts  = 4
)

// TippingPoint is the load, in requests a second, above which the stuck app
// cannot recover. Once every query is timing out, each request costs the
// database MaxAttempts queries. If that is more than the database can answer,
// the backlog never clears:
//
//	200 queries a second / 4 attempts = 50 requests a second
const TippingPoint = int(time.Second/QueryTime) / MaxAttempts

// Shop is a web app that needs one database query for each request.
type Shop struct {
	db     *client
	budget *retryBudget // nil means retry every failure
}

// NewStuckShop retries every failed query, up to MaxAttempts. This looks
// sensible and works fine on a good day. After a shock at a load above
// TippingPoint, its own retries keep the database too busy to catch up.
func NewStuckShop(dbAddr string) *Shop {
	return &Shop{db: newClient(dbAddr)}
}

// NewFixedShop is the same app with a retry budget: retries may add at most
// about 10% more queries, so they can never overload the database by themselves.
func NewFixedShop(dbAddr string) *Shop {
	return &Shop{db: newClient(dbAddr), budget: &retryBudget{perRequest: 0.1, max: 10}}
}

// Close drops the database connection.
func (s *Shop) Close() { s.db.close() }

// Buy does the work of one request.
func (s *Shop) Buy() error {
	if s.budget != nil {
		s.budget.earn()
	}
	for attempt := 1; ; attempt++ {
		err := s.db.query(QueryTimeout)
		if err == nil {
			return nil
		}
		if attempt == MaxAttempts || (s.budget != nil && !s.budget.spend()) {
			return fmt.Errorf("gave up after %d attempts: %w", attempt, err)
		}
	}
}

// ServeHTTP answers with 200 if the query worked and 503 if not. /about needs no
// query, so it always works.
func (s *Shop) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/about" {
		fmt.Fprintln(w, "a small shop")
		return
	}
	if err := s.Buy(); err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	fmt.Fprintln(w, "ok")
}

// retryBudget earns a fraction of a retry for every request and spends a whole
// one for every retry.
type retryBudget struct {
	perRequest, max float64

	mu     sync.Mutex
	tokens float64
}

func (b *retryBudget) earn() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.tokens = min(b.max, b.tokens+b.perRequest)
}

func (b *retryBudget) spend() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}
