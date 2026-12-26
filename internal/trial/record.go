package trial

import (
	"sync"
	"time"

	"github.com/N9601/afterspark/internal/load"
)

// tooLate is how far behind schedule a request can go out before it counts as
// a fault in the test and not in the app.
const tooLate = 100 * time.Millisecond

// record keeps every result of a trial.
type record struct {
	mu      sync.Mutex
	results []load.Result
}

func (r *record) add(res load.Result) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.results = append(r.results, res)
}

// share returns what part of the requests due in [from, to) worked, and how many
// there were.
func (r *record) share(from, to time.Time) (float64, int) {
	return r.count(from, to, func(res load.Result) bool { return res.OK })
}

// kind returns the same for one kind of request.
func (r *record) kind(kind int, from, to time.Time) (float64, int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	n, ok := 0, 0
	for _, res := range r.results {
		if res.Kind != kind || res.Due.Before(from) || !res.Due.Before(to) {
			continue
		}
		n++
		if res.OK {
			ok++
		}
	}
	if n == 0 {
		return 0, 0
	}
	return float64(ok) / float64(n), n
}

// why returns the most common reason that requests of one kind failed, or of any
// kind if kind is -1. It is "" if none failed.
func (r *record) why(kind int, from, to time.Time) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	count := map[string]int{}
	most := ""
	for _, res := range r.results {
		if res.OK || (kind >= 0 && res.Kind != kind) || res.Due.Before(from) || !res.Due.Before(to) {
			continue
		}
		if count[res.Why]++; count[res.Why] > count[most] {
			most = res.Why
		}
	}
	return most
}

// lateShare returns what part of the requests since from went out late.
func (r *record) lateShare(from time.Time) float64 {
	share, _ := r.count(from, time.Now(), func(res load.Result) bool { return res.Late > tooLate })
	return share
}

// ranOutOfPorts reports whether any request since from could not be sent.
func (r *record) ranOutOfPorts(from time.Time) bool {
	share, _ := r.count(from, time.Now(), func(res load.Result) bool { return res.NoPort })
	return share > 0
}

func (r *record) count(from, to time.Time, match func(load.Result) bool) (float64, int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	n, hits := 0, 0
	for _, res := range r.results {
		if res.Due.Before(from) || !res.Due.Before(to) {
			continue
		}
		n++
		if match(res) {
			hits++
		}
	}
	if n == 0 {
		return 0, 0
	}
	return float64(hits) / float64(n), n
}
