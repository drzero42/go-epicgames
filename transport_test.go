package epicgames

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestARateLimitIsWaitedOut(t *testing.T) {
	tests := []struct {
		name       string
		limit      func(w http.ResponseWriter)
		wantWaits  []time.Duration
		retryAfter time.Duration
	}{
		{
			name: "429 that says how long",
			limit: func(w http.ResponseWriter) {
				w.Header().Set("Retry-After", "7")
				w.WriteHeader(http.StatusTooManyRequests)
			},
			wantWaits: []time.Duration{7 * time.Second, 7 * time.Second},
		},
		{
			name:      "429 that does not",
			limit:     func(w http.ResponseWriter) { w.WriteHeader(http.StatusTooManyRequests) },
			wantWaits: []time.Duration{5 * time.Second, 10 * time.Second},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, f := newFake(t, func(w http.ResponseWriter, r request) {})
			f.srv.Config.Handler = limitedThen(2, tt.limit, `[{"accountId":"account-1","artifactId":"app","totalTime":60}]`)

			played, err := c.Playtime(context.Background(), testSignIn())
			if err != nil {
				t.Fatal(err)
			}
			if len(played) != 1 {
				t.Errorf("got %d records after the limit lifted", len(played))
			}
			if got := f.waited(); !equalDurations(got, tt.wantWaits) {
				t.Errorf("the client waited %v, want %v", got, tt.wantWaits)
			}
		})
	}
}

func TestARateLimitThatOutlastsThePatienceIsATypedError(t *testing.T) {
	c, f := newFake(t, func(w http.ResponseWriter, r request) {
		w.Header().Set("Retry-After", "40")
		w.WriteHeader(http.StatusTooManyRequests)
	}, WithRateLimitPatience(time.Minute))

	_, err := c.Playtime(context.Background(), testSignIn())

	if !errors.Is(err, ErrRateLimited) {
		t.Fatalf("err = %v, want a rate limit", err)
	}
	var limit *RateLimitError
	if !errors.As(err, &limit) {
		t.Fatalf("the error is a %T, want a *RateLimitError", err)
	}
	if limit.Service != ServiceLibrary || limit.RetryAfter != 40*time.Second || limit.Waited != 40*time.Second {
		t.Errorf("the error says %+v", limit)
	}
	var e *Error
	if !errors.As(err, &e) || e.Status != http.StatusTooManyRequests {
		t.Errorf("the answer that carried the limit cannot be reached from the error")
	}
	if errors.Is(err, ErrUnexpectedAnswer) {
		t.Errorf("a rate limit is taken for an unexpected answer")
	}
	if got := len(f.seen()); got != 2 {
		t.Errorf("%d requests were made, want 2: one wait of 40s fits in a minute, two do not", got)
	}
}

func TestOnlyA429IsWaitedOut(t *testing.T) {
	c, f := newFake(t, func(w http.ResponseWriter, r request) {
		epicError(w, http.StatusForbidden, "errors.com.epicgames.common.throttled", 1041, "Wait 3 seconds")
	})
	_, err := c.Playtime(context.Background(), testSignIn())
	if !errors.Is(err, ErrForbidden) || errors.Is(err, ErrRateLimited) {
		t.Errorf("err = %v, want Epic's answer as it is", err)
	}
	if len(f.seen()) != 1 || len(f.waited()) != 0 {
		t.Errorf("%d requests and waits %v, want one request and no wait", len(f.seen()), f.waited())
	}
}

func TestALimitHoldsTheNextCallBackAlsoWhenThisOneGivesUp(t *testing.T) {
	var limited atomic.Bool
	limited.Store(true)
	c, f := newFake(t, func(w http.ResponseWriter, r request) {
		if limited.Swap(false) {
			w.Header().Set("Retry-After", "40")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		answer(w, http.StatusOK, `[]`)
	}, WithRateLimitPatience(0))

	if _, err := c.Playtime(context.Background(), testSignIn()); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("err = %v, want a rate limit", err)
	}
	if _, err := c.Playtime(context.Background(), testSignIn()); err != nil {
		t.Fatal(err)
	}
	if got := f.waited(); !equalDurations(got, []time.Duration{40 * time.Second}) {
		t.Errorf("the next call waited %v, want the 40s Epic asked for", got)
	}
}

func TestNoPatienceFailsARateLimitAtOnce(t *testing.T) {
	c, f := newFake(t, func(w http.ResponseWriter, r request) {
		w.WriteHeader(http.StatusTooManyRequests)
	}, WithRateLimitPatience(0))

	_, err := c.Playtime(context.Background(), testSignIn())
	if !errors.Is(err, ErrRateLimited) {
		t.Fatalf("err = %v, want a rate limit", err)
	}
	if len(f.seen()) != 1 || len(f.waited()) != 0 {
		t.Errorf("%d requests and waits %v, want one request and no wait", len(f.seen()), f.waited())
	}
}

func TestAContextThatEndsWhileWaitingOutALimit(t *testing.T) {
	c, _ := newFake(t, func(w http.ResponseWriter, r request) {
		w.WriteHeader(http.StatusTooManyRequests)
	})
	ctx, cancel := context.WithCancel(context.Background())
	c.sleep = func(ctx context.Context, d time.Duration) error {
		if d > 0 {
			cancel()
		}
		return ctx.Err()
	}

	_, err := c.Playtime(ctx, testSignIn())
	if !errors.Is(err, ErrRateLimited) || !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want both a rate limit and the context's error", err)
	}
}

func TestEpicThatCannotBeReached(t *testing.T) {
	c, f := newFake(t, func(w http.ResponseWriter, r request) {})
	f.srv.Close()

	_, err := c.Playtime(context.Background(), testSignIn())
	if !errors.Is(err, ErrUnreachable) {
		t.Fatalf("err = %v, want unreachable", err)
	}
	var u *UnreachableError
	if !errors.As(err, &u) || u.Service != ServiceLibrary {
		t.Errorf("the error does not say which service: %#v", err)
	}
	if strings.Contains(err.Error(), "account-1") {
		t.Errorf("the error holds the account id: %v", err)
	}
}

func TestACancelledContextIsNotEpicBeingUnreachable(t *testing.T) {
	c, _ := newFake(t, func(w http.ResponseWriter, r request) {
		answer(w, http.StatusOK, `[]`)
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	c.sleep = func(context.Context, time.Duration) error { return nil }

	_, err := c.Playtime(ctx, testSignIn())
	if !errors.Is(err, context.Canceled) || errors.Is(err, ErrUnreachable) {
		t.Errorf("err = %v, want the context's error and not unreachable", err)
	}
}

func TestAnAnswerThatIsNotEpics(t *testing.T) {
	tests := []struct {
		name   string
		handle func(w http.ResponseWriter, r request)
		status int
	}{
		{
			name: "a challenge page",
			handle: func(w http.ResponseWriter, r request) {
				w.Header().Set("Content-Type", "text/html")
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte("<html>Just a moment...</html>"))
			},
			status: http.StatusForbidden,
		},
		{
			name: "JSON of another shape",
			handle: func(w http.ResponseWriter, r request) {
				answer(w, http.StatusOK, `{"data":"not an object"}`)
			},
			status: http.StatusOK,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, _ := newFake(t, tt.handle)
			_, err := c.MyAccount(context.Background(), testSignIn())
			if !errors.Is(err, ErrUnexpectedAnswer) {
				t.Fatalf("err = %v, want an unexpected answer", err)
			}
			if errors.Is(err, ErrForbidden) || errors.Is(err, ErrSignInAgain) {
				t.Errorf("a changed Epic is mistaken for a refusal: %v", err)
			}
			var e *Error
			if !errors.As(err, &e) || e.Service != ServiceStore || e.Status != tt.status {
				t.Errorf("the error does not say which service answered what: %#v", err)
			}
		})
	}
}

func TestARedirectedStoreCallIsAnUnexpectedAnswer(t *testing.T) {
	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("the redirect was followed with a %s, want a GET", r.Method)
		}
		answer(w, http.StatusBadRequest, `{"errors":[{"message":"GraphQL operations must contain a non-empty query","status":500}]}`)
	}))
	defer elsewhere.Close()
	c, _ := newFake(t, func(w http.ResponseWriter, r request) {
		w.Header().Set("Location", elsewhere.URL+"/moved/account-1?id=account-1")
		w.WriteHeader(http.StatusFound)
	})

	_, err := c.MyAccount(context.Background(), testSignIn())

	checkKind(t, err, ErrUnexpectedAnswer)
	host := strings.TrimPrefix(elsewhere.URL, "http://")
	var e *Error
	if !errors.As(err, &e) || e.Service != ServiceStore || e.Status != http.StatusBadRequest || e.RedirectedTo != host {
		t.Errorf("the error does not say which service was redirected where: %#v", err)
	}
	if !strings.Contains(err.Error(), "redirected") || !strings.Contains(err.Error(), host) {
		t.Errorf("the error does not name the redirect: %v", err)
	}
	if all := fmt.Sprintf("%v %+v", err, *e); strings.Contains(all, "moved") || strings.Contains(all, "account-1") {
		t.Errorf("the error holds more of the redirect's address than its host: %s", all)
	}
}

func TestWhateverARedirectEndsInIsAnUnexpectedAnswer(t *testing.T) {
	const refused = `{"errorCode":"errors.com.epicgames.account.auth_token.invalid_refresh_token","errorMessage":"Sorry"}`
	store := func(c *Client) error { _, err := c.MyAccount(context.Background(), testSignIn()); return err }
	library := func(c *Client) error { _, err := c.Playtime(context.Background(), testSignIn()); return err }
	account := func(c *Client) error { _, err := c.Renew(context.Background(), testSignIn()); return err }
	tests := []struct {
		name   string
		call   func(c *Client) error
		status int
		body   string
	}{
		{"a success from the store", store, http.StatusOK, `{"data":{"Account":{"myAccount":{"id":"account-1"}}}}`},
		{"a success from the library", library, http.StatusOK, `[]`},
		{"a sign-in", account, http.StatusOK, `{"access_token":"access-2"}`},
		{"a dead sign-in", account, http.StatusBadRequest, refused},
		{"401", library, http.StatusUnauthorized, refused},
		{"403", library, http.StatusForbidden, refused},
		{"404", library, http.StatusNotFound, refused},
		{"429", library, http.StatusTooManyRequests, ``},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, f := newFake(t, func(w http.ResponseWriter, r request) {
				if r.Path != "/elsewhere" {
					w.Header().Set("Location", "/elsewhere")
					w.WriteHeader(http.StatusFound)
					return
				}
				answer(w, tt.status, tt.body)
			})
			err := tt.call(c)
			checkKind(t, err, ErrUnexpectedAnswer)
			var e *Error
			if !errors.As(err, &e) || e.Status != tt.status || e.RedirectedTo == "" {
				t.Errorf("the error does not say what answered after the redirect: %#v", err)
			}
			if len(f.seen()) != 2 || len(f.waited()) != 0 {
				t.Errorf("%d requests and waits %v, want the call, the redirect and no wait", len(f.seen()), f.waited())
			}
		})
	}
}

func TestARedirectTheHTTPClientDoesNotFollowIsAnUnexpectedAnswer(t *testing.T) {
	tests := []struct{ name, contentType, body string }{
		{"a page", "text/html", "<html>302 Found</html>"},
		{"GraphQL errors", "application/json", `{"errors":[{"message":"Sorry","status":404}]}`},
		{"Epic's error document", "application/json", `{"errorCode":"errors.com.epicgames.account.auth_token.invalid_refresh_token"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, f := newFake(t, func(w http.ResponseWriter, r request) {
				w.Header().Set("Content-Type", tt.contentType)
				w.Header().Set("Location", "/elsewhere")
				w.WriteHeader(http.StatusFound)
				_, _ = w.Write([]byte(tt.body))
			})
			// The fake's own HTTP client, which the caller would have set up so.
			f.srv.Client().CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

			_, err := c.MyAccount(context.Background(), testSignIn())

			checkKind(t, err, ErrUnexpectedAnswer)
			var e *Error
			if !errors.As(err, &e) || e.Status != http.StatusFound || e.RedirectedTo != "" {
				t.Errorf("the error does not say Epic answered with the redirect itself: %#v", err)
			}
			if len(f.seen()) != 1 {
				t.Errorf("%d requests were made, want 1", len(f.seen()))
			}
		})
	}
}

func TestTheStatusesACallerTellsApart(t *testing.T) {
	tests := []struct {
		name   string
		status int
		code   string
		want   error
	}{
		{"no access token", http.StatusUnauthorized, "errors.com.epicgames.common.authentication.authentication_failed", ErrUnauthorized},
		{"somebody else's account", http.StatusForbidden, "errors.com.epicgames.common.missing_permission", ErrForbidden},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, _ := newFake(t, func(w http.ResponseWriter, r request) {
				epicError(w, tt.status, tt.code, 1, "Sorry")
			})
			_, err := c.Playtime(context.Background(), testSignIn())
			if !errors.Is(err, tt.want) {
				t.Errorf("err = %v, want %v", err, tt.want)
			}
			if errors.Is(err, ErrUnexpectedAnswer) {
				t.Errorf("Epic's own error is taken for an unexpected answer")
			}
		})
	}
}

func TestRequestsAreSpacedByThePace(t *testing.T) {
	p := &pacer{interval: time.Second}
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	if got := p.reserve(now); got != 0 {
		t.Errorf("the first request waits %v", got)
	}
	if got := p.reserve(now); got != time.Second {
		t.Errorf("a second request at the same moment waits %v, want 1s", got)
	}
	if got := p.reserve(now); got != 2*time.Second {
		t.Errorf("a third waits %v, want 2s", got)
	}
	if got := p.reserve(now.Add(10 * time.Second)); got != 0 {
		t.Errorf("a request long after waits %v", got)
	}
	p.hold(now.Add(40 * time.Second))
	if got := p.reserve(now.Add(11 * time.Second)); got != 29*time.Second {
		t.Errorf("a request during a hold waits %v, want 29s", got)
	}
}

func TestTheStoreIsPacedApartFromTheOtherServices(t *testing.T) {
	c, err := New(http.DefaultClient, WithPace(ServiceCatalog, 0))
	if err != nil {
		t.Fatal(err)
	}
	if got := c.pacers[ServiceStore].interval; got != time.Second {
		t.Errorf("the store's pace is %v, want 1s", got)
	}
	if got := c.pacers[ServiceCatalog].interval; got != 0 {
		t.Errorf("the catalog's pace is %v after WithPace(…, 0)", got)
	}
	if got := c.pacers[ServiceLibrary].interval; got != 150*time.Millisecond {
		t.Errorf("the library's pace is %v, want 150ms", got)
	}
}

func TestRetryAfter(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		value string
		want  time.Duration
	}{
		{"", 0},
		{"30", 30 * time.Second},
		{"-5", 0},
		{"Thu, 01 Jan 2026 12:01:00 GMT", time.Minute},
		{"Thu, 01 Jan 2026 11:00:00 GMT", 0},
		{"soon", 0},
	}
	for _, tt := range tests {
		h := http.Header{}
		if tt.value != "" {
			h.Set("Retry-After", tt.value)
		}
		if got := retryAfter(h, now); got != tt.want {
			t.Errorf("retryAfter(%q) = %v, want %v", tt.value, got, tt.want)
		}
	}
}

// limitedThen answers the first n requests with limit and the rest with
// body.
func limitedThen(n int, limit func(w http.ResponseWriter), body string) http.Handler {
	var seen atomic.Int64
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if seen.Add(1) <= int64(n) {
			limit(w)
			return
		}
		answer(w, http.StatusOK, body)
	})
}

func equalDurations(a, b []time.Duration) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestACallThatNeedsASignInIsNotSentWithoutOne(t *testing.T) {
	c, f := newFake(t, func(w http.ResponseWriter, r request) {
		t.Errorf("Epic was asked: %s %s", r.Method, r.Path)
		answer(w, http.StatusOK, `{}`)
	})
	ctx := context.Background()
	var none SignIn
	calls := map[string]func() error{
		"LauncherAssets":   func() error { _, err := c.LauncherAssets(ctx, none, "Windows"); return err },
		"LibraryPage":      func() error { _, err := c.LibraryPage(ctx, none, LibraryParams{}, ""); return err },
		"Library":          func() error { _, err := c.Library(ctx, none, LibraryParams{}); return err },
		"EntitlementsPage": func() error { _, err := c.EntitlementsPage(ctx, none, 0, 10); return err },
		"Entitlements":     func() error { _, err := c.Entitlements(ctx, none); return err },
		"Playtime":         func() error { _, err := c.Playtime(ctx, none); return err },
		"CatalogItems":     func() error { _, err := c.CatalogItems(ctx, none, "ns", []string{"a"}, CatalogParams{}); return err },
		"OffersPage":       func() error { _, err := c.OffersPage(ctx, none, "ns", OfferParams{}, 0, 10); return err },
		"Offers":           func() error { _, err := c.Offers(ctx, none, "ns", OfferParams{}); return err },
		"StoreLibraryPage": func() error { _, err := c.StoreLibraryPage(ctx, none, StoreLibraryParams{}, ""); return err },
		"StoreLibrary":     func() error { _, err := c.StoreLibrary(ctx, none, StoreLibraryParams{}); return err },
		"Wishlist":         func() error { _, err := c.Wishlist(ctx, none, WishlistParams{}); return err },
		"PlayerAchievements": func() error {
			_, err := c.PlayerAchievements(ctx, none, []string{"ns"})
			return err
		},
		"PlayerAchievementTotals": func() error {
			_, err := c.PlayerAchievementTotals(ctx, none, []string{"ns"})
			return err
		},
		"AccountByDisplayName": func() error { _, err := c.AccountByDisplayName(ctx, none, "Player One"); return err },
		"MyAccount":            func() error { _, err := c.MyAccount(ctx, none); return err },
		"Verify":               func() error { _, err := c.Verify(ctx, none); return err },
	}
	for name, call := range calls {
		if err := call(); !errors.Is(err, ErrUnauthorized) {
			t.Errorf("%s without a sign-in: err = %v, want one that is ErrUnauthorized", name, err)
		}
	}
	if _, err := c.Renew(ctx, none); !errors.Is(err, ErrSignInAgain) {
		t.Errorf("Renew without a refresh token: err = %v, want one that is ErrSignInAgain", err)
	}
	if _, _, err := c.Fresh(ctx, none); !errors.Is(err, ErrSignInAgain) {
		t.Errorf("Fresh without a sign-in: err = %v, want one that is ErrSignInAgain", err)
	}
	if n := len(f.seen()); n != 0 {
		t.Errorf("%d requests were made", n)
	}
}

func TestACallThatNeedsTheAccountIDIsNotSentWithoutIt(t *testing.T) {
	// With a pace, a second request to a service would wait: a refused call
	// takes no turn.
	c, f := newFake(t, func(w http.ResponseWriter, r request) {
		t.Errorf("Epic was asked: %s %s", r.Method, r.Path)
		answer(w, http.StatusOK, `{}`)
	}, WithPace(ServiceLibrary, time.Second), WithPace(ServiceEntitlement, time.Second), WithPace(ServiceStore, time.Second))
	ctx := context.Background()
	s := testSignIn()
	s.AccountID = ""
	tests := []struct {
		method string
		// says is what the error calls the call.
		says string
		call func() error
	}{
		{"Playtime", "hours played", func() error { _, err := c.Playtime(ctx, s); return err }},
		{"EntitlementsPage", "entitlements", func() error { _, err := c.EntitlementsPage(ctx, s, 0, 10); return err }},
		{"Entitlements", "entitlements", func() error { _, err := c.Entitlements(ctx, s); return err }},
		{"PlayerAchievements", "player achievements", func() error {
			_, err := c.PlayerAchievements(ctx, s, names("ns", 100))
			return err
		}},
		{"PlayerAchievementTotals", "player achievement totals", func() error {
			_, err := c.PlayerAchievementTotals(ctx, s, names("ns", 100))
			return err
		}},
	}
	for _, tt := range tests {
		t.Run(tt.method, func(t *testing.T) {
			err := tt.call()
			checkKind(t, err, ErrUnauthorized)
			for _, want := range []string{tt.says + ":", "not sent", "no account id"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("the error does not say %q: %v", want, err)
				}
			}
		})
	}
	if n := len(f.seen()); n != 0 {
		t.Errorf("%d requests were made", n)
	}
	if waits := f.waited(); len(waits) != 0 {
		t.Errorf("the refused calls waited %v for their turn", waits)
	}
}

func TestACallThatNeedsNoSignInIsSentWithoutOne(t *testing.T) {
	ctx := context.Background()
	var none SignIn
	offers := []OfferRef{{Namespace: "ns", ID: "offer"}}
	const (
		games   = `{"data":{"Achievement":{"n0":{"productId":null,"achievementSets":[]}}}}`
		prices  = `{"data":{"Catalog":{"n0":{"id":"offer","namespace":"ns"}}}}`
		search  = `{"data":{"Catalog":{"searchStore":{"elements":[],"paging":{"start":0,"count":40,"total":0}}}}}`
		profile = `{"data":{"PlayerProfile":{"playerProfile":{"epicAccountId":"account-2",
			"productAchievements":{"message":"Request failed with status code 404"}}}}}`
	)
	tests := []struct {
		method string
		answer string
		call   func(c *Client) error
	}{
		{"Accounts", `{"data":{"Account":{"accounts":[]}}}`, func(c *Client) error {
			_, err := c.Accounts(ctx, none, []string{"account-2"})
			return err
		}},
		{"Profile", profile, func(c *Client) error { _, err := c.Profile(ctx, none, "account-2"); return err }},
		{"AchievementTotals", games, func(c *Client) error {
			_, err := c.AchievementTotals(ctx, none, []string{"ns"})
			return err
		}},
		{"Achievements", games, func(c *Client) error {
			_, err := c.Achievements(ctx, none, "en", []string{"ns"})
			return err
		}},
		{"StorePrices", prices, func(c *Client) error { _, err := c.StorePrices(ctx, none, "DK", offers); return err }},
		{"StoreOffers", prices, func(c *Client) error { _, err := c.StoreOffers(ctx, none, "DK", offers); return err }},
		{"StoreSearchPage", search, func(c *Client) error {
			_, err := c.StoreSearchPage(ctx, none, StoreSearchParams{Keywords: "hades"}, 0)
			return err
		}},
		{"StoreSearch", search, func(c *Client) error {
			_, err := c.StoreSearch(ctx, none, StoreSearchParams{Keywords: "hades"}, 40)
			return err
		}},
		{"ProfileAchievementTotals", profile, func(c *Client) error {
			_, err := c.ProfileAchievementTotals(ctx, none, "account-2", "product-1")
			return err
		}},
		{"ProfileAchievements", profile, func(c *Client) error {
			_, err := c.ProfileAchievements(ctx, none, "account-2", "product-1")
			return err
		}},
	}
	for _, tt := range tests {
		t.Run(tt.method, func(t *testing.T) {
			c, f := newFake(t, func(w http.ResponseWriter, r request) { answer(w, http.StatusOK, tt.answer) })
			if err := tt.call(c); err != nil {
				t.Fatal(err)
			}
			seen := f.seen()
			if len(seen) != 1 {
				t.Fatalf("%d requests were made, want 1", len(seen))
			}
			if got, sent := seen[0].Header["Authorization"]; sent {
				t.Errorf("an Authorization header was sent: %q", got)
			}
		})
	}
}

func TestAnEmptyListAsksEpicNothing(t *testing.T) {
	c, f := newFake(t, func(w http.ResponseWriter, r request) { answer(w, http.StatusOK, `{}`) })
	ctx := context.Background()
	var none SignIn
	if items, err := c.CatalogItems(ctx, none, "ns", nil, CatalogParams{}); err != nil || len(items) != 0 {
		t.Errorf("CatalogItems gave %v, %v", items, err)
	}
	if records, err := c.PlayerAchievements(ctx, none, nil); err != nil || len(records) != 0 {
		t.Errorf("PlayerAchievements gave %v, %v", records, err)
	}
	if records, err := c.PlayerAchievementTotals(ctx, none, nil); err != nil || len(records) != 0 {
		t.Errorf("PlayerAchievementTotals gave %v, %v", records, err)
	}
	if n := len(f.seen()); n != 0 {
		t.Errorf("%d requests were made", n)
	}
}
