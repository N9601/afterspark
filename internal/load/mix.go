package load

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

// Request is one kind of request in the traffic.
type Request struct {
	Name   string // unique, and safe to show: it never holds a query or a header
	Method string
	URL    string
	Header http.Header
	Body   string
	Weight int // how often it is sent, compared with the others
}

// Get is a plain request for one address.
func Get(address string) Request {
	return Request{Name: "GET", Method: http.MethodGet, URL: address, Weight: 1}
}

// new makes the request to send. Its body can be sent again if the app
// redirects or a kept connection turns out to be closed.
func (r Request) new() (*http.Request, error) {
	var body io.Reader
	if r.Body != "" {
		body = strings.NewReader(r.Body)
	}
	req, err := http.NewRequest(r.Method, r.URL, body)
	if err != nil {
		return nil, err
	}
	for k, v := range r.Header {
		req.Header[k] = v
	}
	if host := r.Header.Get("Host"); host != "" {
		req.Host = host // Go ignores it in the headers
	}
	return req, nil
}

// maxWeight keeps the order of a mix short enough to work out in advance.
const maxWeight = 1000

// order spreads the requests out evenly by weight, so that every stretch of
// traffic has close to the right mix. It returns indexes, to be repeated.
func order(mix []Request) []int {
	total := 0
	for _, r := range mix {
		total += r.Weight
	}
	credit := make([]int, len(mix))
	out := make([]int, 0, total)
	for range total {
		best := 0
		for i, r := range mix {
			credit[i] += r.Weight
			if credit[i] > credit[best] {
				best = i
			}
		}
		credit[best] -= total
		out = append(out, best)
	}
	return out
}

// ReadMix reads a list of requests, written as JSON. Paths belong to the app at
// base, so a list cannot aim traffic at any other address. ${NAME}
// in a path, header or body is replaced by what env gives for it, which keeps
// passwords and tokens out of the file.
func ReadMix(file io.Reader, base string, env func(string) (string, bool)) ([]Request, error) {
	app, err := url.Parse(base)
	if err != nil || app.Host == "" || (app.Scheme != "http" && app.Scheme != "https") {
		return nil, errors.New("the app's address must look like http://localhost:8080")
	}
	if strings.Trim(app.Path, "/") != "" || app.RawQuery != "" {
		return nil, errors.New("with a list of requests, the app's address must have no path: put the paths in the list")
	}
	var list []struct {
		Name    string            `json:"name"`
		Method  string            `json:"method"`
		Path    string            `json:"path"`
		Headers map[string]string `json:"headers"`
		Body    any               `json:"body"`
		Weight  *int              `json:"weight"`
	}
	in := json.NewDecoder(file)
	in.DisallowUnknownFields()
	in.UseNumber()
	if err := in.Decode(&list); err != nil {
		return nil, fmt.Errorf("it must be a JSON list of requests: %w", err)
	}
	if _, err := in.Token(); err != io.EOF {
		return nil, errors.New("there is something after the end of the list")
	}
	if len(list) == 0 {
		return nil, errors.New("the list has no requests")
	}

	fill := filler{env: env}
	seen := map[string]bool{}
	var mix []Request
	for i, item := range list {
		bad := func(format string, args ...any) error {
			return fmt.Errorf("request %d: %s", i+1, fmt.Sprintf(format, args...))
		}
		// The name is taken before anything is filled in, so it holds no secret.
		plain, _, _ := strings.Cut(item.Path, "?")
		r := Request{Name: item.Name, Method: strings.ToUpper(item.Method), Weight: 1, Header: http.Header{}}
		if r.Method == "" {
			r.Method = http.MethodGet
		}
		if r.Name == "" {
			r.Name = r.Method + " " + plain
		}
		if seen[r.Name] {
			return nil, bad("there are two called %q, so give each a different \"name\"", r.Name)
		}
		seen[r.Name] = true
		if item.Weight != nil {
			r.Weight = *item.Weight
		}
		if r.Weight < 1 || r.Weight > maxWeight {
			return nil, bad("the weight must be from 1 to %d", maxWeight)
		}
		if !strings.HasPrefix(item.Path, "/") || strings.HasPrefix(item.Path, "//") {
			return nil, bad("the path must start with a single /")
		}
		r.URL = app.Scheme + "://" + app.Host + fill.text(item.Path)
		if app.User != nil {
			r.URL = app.Scheme + "://" + app.User.String() + "@" + app.Host + fill.text(item.Path)
		}
		switch body := item.Body.(type) {
		case nil:
		case string:
			r.Body = fill.text(body)
		default:
			var b bytes.Buffer
			out := json.NewEncoder(&b)
			out.SetEscapeHTML(false)
			if err := out.Encode(fill.json(body)); err != nil {
				return nil, bad("%v", err)
			}
			r.Body = strings.TrimSpace(b.String())
			r.Header.Set("Content-Type", "application/json")
		}
		for k, v := range item.Headers {
			r.Header.Set(k, fill.text(v))
		}
		if fill.missing != "" {
			return nil, bad("the environment variable %s is not set", fill.missing)
		}
		if _, err := r.new(); err != nil {
			// The error itself could repeat a filled-in secret.
			return nil, bad("the method or path is not valid")
		}
		mix = append(mix, r)
	}
	return mix, nil
}

var variable = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}`)

type filler struct {
	env     func(string) (string, bool)
	missing string
}

func (f *filler) text(s string) string {
	return variable.ReplaceAllStringFunc(s, func(found string) string {
		name := found[2 : len(found)-1]
		value, ok := f.env(name)
		if !ok {
			f.missing = name
		}
		return value
	})
}

// json fills in the strings inside a JSON value.
func (f *filler) json(v any) any {
	switch v := v.(type) {
	case string:
		return f.text(v)
	case []any:
		for i := range v {
			v[i] = f.json(v[i])
		}
	case map[string]any:
		for k := range v {
			v[k] = f.json(v[k])
		}
	}
	return v
}
