package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	epicgames "github.com/drzero42/go-epicgames"
)

// fakeEpic answers the few calls these tests make, and records the access
// tokens it was asked with.
type fakeEpic struct {
	srv *httptest.Server

	mu     sync.Mutex
	tokens []string
	forms  []string
}

func newFakeEpic(t *testing.T) *fakeEpic {
	t.Helper()
	f := &fakeEpic{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.tokens = append(f.tokens, r.Header.Get("Authorization"))
		f.forms = append(f.forms, string(body))
		f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/account/api/oauth/token":
			if strings.Contains(string(body), "code=bad") {
				w.WriteHeader(http.StatusBadRequest)
				io.WriteString(w, `{"errorCode":"errors.com.epicgames.account.oauth.authorization_code_not_found","errorMessage":"Sorry","numericErrorCode":18059}`)
				return
			}
			io.WriteString(w, `{"access_token":"new-access","expires_at":"2099-01-01T00:00:00.000Z","refresh_token":"new-refresh",
				"refresh_expires_at":"2099-06-01T00:00:00.000Z","account_id":"account-1","displayName":"Player One"}`)
		case "/library/api/public/items":
			io.WriteString(w, `{"records":[{"namespace":"ns1","catalogItemId":"item1","appName":"app1","acquisitionDate":"2026-01-02T15:04:05.678Z"}],
				"responseMetadata":{"stateToken":"st"}}`)
		case "/graphql":
			if strings.Contains(string(body), "catalogOffer") {
				io.WriteString(w, `{"data":{"Catalog":{"n0":{"id":"here","namespace":"ns","price":{"totalPrice":{"originalPrice":5900,
					"discountPrice":2950,"discount":2950,"currencyCode":"DKK"}}},"n1":null}},
					"errors":[{"message":"Request failed with status code 404","path":["Catalog","n1"],"status":404}]}`)
				return
			}
			if strings.Contains(string(body), "searchStore") {
				io.WriteString(w, `{"data":{"Catalog":{"searchStore":{"elements":[{"id":"found","namespace":"ns","price":{"totalPrice":{
					"originalPrice":5900,"discountPrice":2950,"discount":2950,"currencyCode":"DKK"}}}],"paging":{"start":0,"count":40,"total":90}}}}}`)
				return
			}
			if strings.Contains(string(body), "wishlistItems") {
				io.WriteString(w, `{"data":{"Wishlist":{"wishlistItems":{"elements":[{"id":"w1","offerId":"offer-1","namespace":"ns",
					"created":"2026-01-02T15:04:05.678Z","updated":"2026-01-02T15:04:05.678Z","offer":null}]}}},
					"errors":[{"message":"socket hang up","path":["Wishlist","wishlistItems","elements",0,"offer"],"status":500}]}`)
				return
			}
			if strings.Contains(string(body), "playerProfile") {
				io.WriteString(w, `{"data":{"PlayerProfile":{"playerProfile":{"epicAccountId":"account-2","displayName":"Other","avatar":null,"privacy":null}}},
					"errors":[{"message":"socket hang up","path":["PlayerProfile","playerProfile","avatar"],"status":500}]}`)
				return
			}
			io.WriteString(w, `{"data":{"Achievement":{"n0":{"productId":"p","sandboxId":"ns1","totalAchievements":3,"totalProductXP":30,"achievementSets":[]}}}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

// invoke runs the program against the fake with a sign-in file in a
// directory of its own.
func (f *fakeEpic) invoke(t *testing.T, path, stdin string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	a := &app{
		stdin:  strings.NewReader(stdin),
		stdout: &out,
		stderr: &errOut,
		http:   f.srv.Client(),
		options: []epicgames.Option{
			epicgames.WithEndpoints(epicgames.Endpoints{
				Account: f.srv.URL, Launcher: f.srv.URL, Library: f.srv.URL, Entitlement: f.srv.URL,
				Catalog: f.srv.URL, Store: f.srv.URL + "/graphql",
			}),
			epicgames.WithPace(epicgames.ServiceStore, 0),
		},
	}
	code = a.run(context.Background(), append([]string{"-signin", path}, args...))
	return code, out.String(), errOut.String()
}

func writeSignIn(t *testing.T, path string, expires time.Time) {
	t.Helper()
	raw, _ := json.Marshal(epicgames.SignIn{
		AccessToken: "old-access", RefreshToken: "old-refresh", ExpiresAt: expires,
		RefreshExpiresAt: time.Now().Add(24 * time.Hour), AccountID: "account-1", DisplayName: "Player One",
	})
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestLoginKeepsTheSignInToTheUser(t *testing.T) {
	f := newFakeEpic(t)
	path := filepath.Join(t.TempDir(), "sub", "signin.json")

	code, stdout, stderr := f.invoke(t, path, `{"redirectUrl":"x","authorizationCode":"good-code","sid":null}`+"\n", "login")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if !strings.Contains(f.forms[0], "code=good-code") {
		t.Errorf("the code was not taken out of the pasted document: %s", f.forms[0])
	}
	if strings.Contains(stdout+stderr, "new-access") || strings.Contains(stdout+stderr, "new-refresh") {
		t.Errorf("a token was printed: %s%s", stdout, stderr)
	}
	if !strings.Contains(stderr, "id/api/redirect?clientId=") || !strings.Contains(stderr, "Signed in as Player One") {
		t.Errorf("the player was not told what to do and what happened: %s", stderr)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("the sign-in file has mode %o, want 600", perm)
	}
	s, err := loadSignIn(path)
	if err != nil || s.AccessToken != "new-access" || s.RefreshToken != "new-refresh" || s.DisplayName != "Player One" {
		t.Errorf("the stored sign-in is %v, %v", s, err)
	}
}

func TestLoginWithARefusedCodeSaysWhatToDo(t *testing.T) {
	f := newFakeEpic(t)
	path := filepath.Join(t.TempDir(), "signin.json")
	code, _, stderr := f.invoke(t, path, "bad\n", "login")
	if code != 1 || !strings.Contains(stderr, "get a new one") {
		t.Errorf("exit %d: %s", code, stderr)
	}
	if _, err := os.Stat(path); err == nil {
		t.Errorf("a sign-in file was written though signing in failed")
	}
}

func TestLibraryPrintsTheRecordsAsJSON(t *testing.T) {
	f := newFakeEpic(t)
	path := filepath.Join(t.TempDir(), "signin.json")
	writeSignIn(t, path, time.Now().Add(10*time.Hour))

	code, stdout, stderr := f.invoke(t, path, "", "library", "-platform", "Mac")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	var records []epicgames.LibraryRecord
	if err := json.Unmarshal([]byte(stdout), &records); err != nil || len(records) != 1 || records[0].AppName != "app1" {
		t.Errorf("printed %s (%v)", stdout, err)
	}
	if len(f.tokens) != 1 || f.tokens[0] != "bearer old-access" {
		t.Errorf("a sign-in good for hours was not used as it is: %v", f.tokens)
	}
}

func TestASignInAboutToRunOutIsRenewedAndStoredFirst(t *testing.T) {
	f := newFakeEpic(t)
	path := filepath.Join(t.TempDir(), "signin.json")
	writeSignIn(t, path, time.Now().Add(time.Minute))

	code, _, stderr := f.invoke(t, path, "", "library")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if len(f.forms) != 2 || !strings.Contains(f.forms[0], "refresh_token=old-refresh") {
		t.Fatalf("requests made: %q", f.forms)
	}
	if f.tokens[1] != "bearer new-access" {
		t.Errorf("the library was asked with %q, want the renewed sign-in", f.tokens[1])
	}
	if s, err := loadSignIn(path); err != nil || s.RefreshToken != "new-refresh" {
		t.Errorf("the renewed sign-in was not stored: %v, %v", s, err)
	}
}

func TestAnonymousNeedsNoSignIn(t *testing.T) {
	f := newFakeEpic(t)
	path := filepath.Join(t.TempDir(), "none.json")

	code, stdout, stderr := f.invoke(t, path, "", "-anonymous", "achievements", "-totals", "ns1")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if !strings.Contains(stdout, `"totalAchievements": 3`) {
		t.Errorf("printed %s", stdout)
	}
	if f.tokens[0] != "" {
		t.Errorf("an Authorization header was sent: %q", f.tokens[0])
	}
}

func TestPricesListsWhatEpicAnsweredInTheOrderAsked(t *testing.T) {
	f := newFakeEpic(t)
	code, stdout, stderr := f.invoke(t, filepath.Join(t.TempDir(), "none.json"), "", "-anonymous", "prices", "-country", "DK", "ns/here", "ns/gone")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	var got []struct {
		ID    string
		Offer *struct{ ID string }
	}
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("printed %s: %v", stdout, err)
	}
	if len(got) != 2 || got[0].ID != "here" || got[0].Offer == nil || got[1].ID != "gone" || got[1].Offer != nil {
		t.Errorf("printed %s, want the offer Epic has and null for the one it does not", stdout)
	}
}

func TestSearchReadsOnePageWhenToldWhere(t *testing.T) {
	f := newFakeEpic(t)
	code, stdout, stderr := f.invoke(t, filepath.Join(t.TempDir(), "none.json"), "",
		"-anonymous", "search", "-country", "DK", "-count", "40", "-on-sale=false", "-start", "0", "some", "game")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	var got struct {
		Offers []struct{ ID string }
		Total  int
	}
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("printed %s: %v", stdout, err)
	}
	if len(got.Offers) != 1 || got.Offers[0].ID != "found" || got.Total != 90 {
		t.Errorf("printed %s, want the page with its total", stdout)
	}
	if len(f.forms) != 1 || !strings.Contains(f.forms[0], `"keywords":"some game"`) || !strings.Contains(f.forms[0], `"onSale":false`) {
		t.Errorf("Epic was asked %v", f.forms)
	}
}

func TestAPartialAnswerIsPrintedWithTheError(t *testing.T) {
	f := newFakeEpic(t)
	path := filepath.Join(t.TempDir(), "signin.json")
	writeSignIn(t, path, time.Now().Add(10*time.Hour))
	for want, args := range map[string][]string{
		"offer-1": {"wishlist", "-offers"},
		"Other":   {"profile", "account-2"},
	} {
		code, stdout, stderr := f.invoke(t, path, "", args...)
		if code == 0 || !strings.Contains(stdout, want) || !strings.Contains(stderr, "socket hang up") {
			t.Errorf("%v: exit %d, printed %q and %q, want what came and the error", args, code, stdout, stderr)
		}
	}
}

func TestAnonymousIsRefusedForWhatNeedsASignIn(t *testing.T) {
	f := newFakeEpic(t)
	code, _, stderr := f.invoke(t, filepath.Join(t.TempDir(), "none.json"), "", "-anonymous", "library")
	if code != 1 || !strings.Contains(stderr, "needs a sign-in") {
		t.Errorf("exit %d: %s", code, stderr)
	}
	if len(f.tokens) != 0 {
		t.Errorf("Epic was asked though the call needs a sign-in")
	}
}

func TestWithoutASignInTheUserIsToldToLogIn(t *testing.T) {
	f := newFakeEpic(t)
	code, _, stderr := f.invoke(t, filepath.Join(t.TempDir(), "none.json"), "", "library")
	if code != 1 || !strings.Contains(stderr, "epicgames login") {
		t.Errorf("exit %d: %s", code, stderr)
	}
	if len(f.tokens) != 0 {
		t.Errorf("Epic was called without a sign-in")
	}
}

func TestWrongArguments(t *testing.T) {
	f := newFakeEpic(t)
	path := filepath.Join(t.TempDir(), "signin.json")
	writeSignIn(t, path, time.Now().Add(10*time.Hour))
	for _, args := range [][]string{
		{},
		{"no-such-command"},
		{"assets"},
		{"prices", "ns/offer"},
		{"prices", "-country", "DK", "not-an-offer"},
		{"search"},
		{"search", "-max", "0", "game"},
		{"achievements"},
		{"achievements", "-all", "ns1"},
	} {
		if code, _, stderr := f.invoke(t, path, "", args...); code != 2 || stderr == "" {
			t.Errorf("%v: exit %d, want 2 and a usage message; got %q", args, code, stderr)
		}
	}
	if len(f.tokens) != 0 {
		t.Errorf("Epic was called for a command that was given wrong arguments")
	}
}

func TestCodeFrom(t *testing.T) {
	for pasted, want := range map[string]string{
		"abc123\n": "abc123",
		`"abc123"`: "abc123",
		`{"authorizationCode":"abc123","redirectUrl":"https://example.com"}`: "abc123",
	} {
		if got, err := codeFrom(pasted); err != nil || got != want {
			t.Errorf("codeFrom(%q) = %q, %v; want %q", pasted, got, err, want)
		}
	}
	for _, pasted := range []string{"", "  \n", `{"authorizationCode":null}`, `{broken`} {
		if got, err := codeFrom(pasted); err == nil {
			t.Errorf("codeFrom(%q) = %q, want an error", pasted, got)
		}
	}
}
