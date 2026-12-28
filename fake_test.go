package epicgames

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"sync"
	"testing"
	"time"
)

// request is one request the fake Epic received.
type request struct {
	Method string
	Path   string
	Query  url.Values
	// RawQuery is the query as the client wrote it.
	RawQuery string
	Header   http.Header
	Body     []byte
	// URLLen is the length of the whole address, as the client sent it.
	URLLen int
}

// form reads the body as a posted form.
func (r request) form(t *testing.T) url.Values {
	t.Helper()
	v, err := url.ParseQuery(string(r.Body))
	if err != nil {
		t.Fatalf("the body is not a form: %v", err)
	}
	return v
}

// graphql reads the body as a GraphQL request.
func (r request) graphql(t *testing.T) (query string, variables map[string]any) {
	t.Helper()
	var doc struct {
		Query     string         `json:"query"`
		Variables map[string]any `json:"variables"`
	}
	if err := json.Unmarshal(r.Body, &doc); err != nil {
		t.Fatalf("the body is not a GraphQL request: %v", err)
	}
	return doc.Query, doc.Variables
}

// fake is a stand-in for Epic: one server answering for every service, as
// docs/epic-games-services.md says Epic does.
type fake struct {
	t   *testing.T
	srv *httptest.Server

	mu       sync.Mutex
	requests []request
	// waits are the pauses the client asked for instead of sleeping, and
	// elapsed is their sum.
	waits   []time.Duration
	elapsed time.Duration
}

// seen returns the requests received so far.
func (f *fake) seen() []request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]request(nil), f.requests...)
}

// waited returns the pauses the client has taken so far.
func (f *fake) waited() []time.Duration {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]time.Duration(nil), f.waits...)
}

// newFake starts a fake Epic that answers with handle, and a Client that
// talks to it without pausing: the pauses it would take are recorded.
func newFake(t *testing.T, handle func(w http.ResponseWriter, r request), opts ...Option) (*Client, *fake) {
	t.Helper()
	f := &fake{t: t}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, hr *http.Request) {
		body, err := io.ReadAll(hr.Body)
		if err != nil {
			t.Errorf("reading the request: %v", err)
		}
		r := request{
			Method:   hr.Method,
			Path:     hr.URL.Path,
			Query:    hr.URL.Query(),
			RawQuery: hr.URL.RawQuery,
			Header:   hr.Header,
			Body:     body,
			URLLen:   len("https://catalog-public-service-prod06.ol.epicgames.com") + len(hr.URL.RequestURI()),
		}
		f.mu.Lock()
		f.requests = append(f.requests, r)
		f.mu.Unlock()
		handle(w, r)
	}))
	t.Cleanup(f.srv.Close)

	all := []Option{
		WithEndpoints(Endpoints{
			Account:     f.srv.URL,
			Launcher:    f.srv.URL,
			Library:     f.srv.URL,
			Entitlement: f.srv.URL,
			Catalog:     f.srv.URL,
			Store:       f.srv.URL + "/graphql",
		}),
	}
	for _, s := range []Service{ServiceAccount, ServiceLauncher, ServiceLibrary, ServiceEntitlement, ServiceCatalog, ServiceStore} {
		all = append(all, WithPace(s, 0))
	}
	c, err := New(f.srv.Client(), append(all, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	// The client's clock stands still except when the client waits, which
	// moves it on by the wait at once.
	start := time.Now()
	c.now = func() time.Time {
		f.mu.Lock()
		defer f.mu.Unlock()
		return start.Add(f.elapsed)
	}
	c.sleep = func(ctx context.Context, d time.Duration) error {
		if d > 0 {
			f.mu.Lock()
			f.waits = append(f.waits, d)
			f.elapsed += d
			f.mu.Unlock()
		}
		return ctx.Err()
	}
	return c, f
}

// testSignIn is a sign-in the fake accepts.
func testSignIn() SignIn {
	return SignIn{
		AccessToken:      "access-1",
		RefreshToken:     "refresh-1",
		AccountID:        "account-1",
		DisplayName:      "Player One",
		ExpiresAt:        time.Now().Add(36 * time.Hour),
		RefreshExpiresAt: time.Now().Add(365 * 24 * time.Hour),
	}
}

// answer writes a JSON answer. A string is sent as it is; anything else is
// marshalled.
func answer(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if s, ok := v.(string); ok {
		_, _ = io.WriteString(w, s)
		return
	}
	_ = json.NewEncoder(w).Encode(v)
}

// epicError writes Epic's error document.
func epicError(w http.ResponseWriter, status int, code string, numeric int, message string) {
	answer(w, status, map[string]any{
		"errorCode":        code,
		"errorMessage":     message,
		"numericErrorCode": numeric,
		"messageVars":      []string{},
	})
}

// checkKind fails the test unless err is of the kind want and of no other.
// An empty want is an error of no kind.
func checkKind(t *testing.T, err error, want Sentinel) {
	t.Helper()
	if err == nil {
		t.Fatalf("there is no error, want one of kind %q", want)
	}
	for _, kind := range []Sentinel{
		ErrCodeRefused, ErrSignInAgain, ErrCorrectiveAction, ErrUnauthorized, ErrForbidden, ErrNotFound,
		ErrPartial, ErrRateLimited, ErrUnreachable, ErrUnexpectedAnswer, ErrSearchLimit,
	} {
		if got := errors.Is(err, kind); got != (kind == want) {
			t.Errorf("errors.Is(err, %q) = %v, want the kind to be %q; err = %v", kind, got, want, err)
		}
	}
}

var aliasPattern = regexp.MustCompile(`\bn(\d+): `)

// aliases returns how many aliased fields a query asks for.
func aliases(query string) int {
	return len(aliasPattern.FindAllString(query, -1))
}

// checkStoreLimits fails the test when a query is more than the store
// accepts: 60 aliases and 2500 tokens.
func checkStoreLimits(t *testing.T, query string) {
	t.Helper()
	if n := aliases(query); n > 60 {
		t.Errorf("the query asks for %d aliased fields, more than the store's 60", n)
	}
	if n := countTokens(query); n > 2500 {
		t.Errorf("the query has %d tokens, more than the store's 2500", n)
	}
}

// names returns prefix-0 … prefix-(n-1).
func names(prefix string, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("%s-%d", prefix, i)
	}
	return out
}
