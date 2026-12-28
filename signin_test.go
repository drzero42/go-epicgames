package epicgames

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// tokenAnswer is the answer to a code exchange or a renewal, with the
// fields Epic sends.
const tokenAnswer = `{
	"access_token": "access-2", "expires_in": 129600, "expires_at": "2026-01-03T03:04:05.678Z",
	"token_type": "bearer",
	"refresh_token": "refresh-2", "refresh_expires": 31540000, "refresh_expires_at": "2027-01-01T15:04:05.678Z",
	"account_id": "account-1", "client_id": "34a02cf8f4414e29b15921876da36f9a", "internal_client": true,
	"client_service": "launcher", "scope": [], "displayName": "Player One", "app": "launcher",
	"in_app_id": "account-1", "product_id": "prod", "application_id": "app",
	"acr": "urn:epic:loa:aal2", "auth_time": "2026-01-01T15:04:05.678Z", "country": "DK"
}`

func TestSignInExchangesTheCode(t *testing.T) {
	c, f := newFake(t, func(w http.ResponseWriter, r request) {
		answer(w, http.StatusOK, tokenAnswer)
	})

	s, err := c.SignIn(context.Background(), "the-code")
	if err != nil {
		t.Fatal(err)
	}

	r := f.seen()[0]
	if r.Method != http.MethodPost || r.Path != "/account/api/oauth/token" {
		t.Errorf("request was %s %s", r.Method, r.Path)
	}
	id := LauncherIdentity()
	wantAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte(id.ClientID+":"+id.ClientSecret))
	if got := r.Header.Get("Authorization"); got != wantAuth {
		t.Errorf("Authorization = %q, want the launcher's id and secret", got)
	}
	if got := r.Header.Get("User-Agent"); got != id.UserAgent {
		t.Errorf("User-Agent = %q, want %q", got, id.UserAgent)
	}
	if got := r.Header.Get("Content-Type"); got != "application/x-www-form-urlencoded" {
		t.Errorf("Content-Type = %q", got)
	}
	form := r.form(t)
	for key, want := range map[string]string{"grant_type": "authorization_code", "code": "the-code", "token_type": "eg1"} {
		if got := form.Get(key); got != want {
			t.Errorf("form %s = %q, want %q", key, got, want)
		}
	}

	if s.AccessToken != "access-2" || s.RefreshToken != "refresh-2" || s.AccountID != "account-1" || s.DisplayName != "Player One" {
		t.Errorf("sign-in decoded wrongly: %#v", s)
	}
	if want := time.Date(2026, 1, 3, 3, 4, 5, 678e6, time.UTC); !s.ExpiresAt.Equal(want) {
		t.Errorf("ExpiresAt = %v, want %v", s.ExpiresAt, want)
	}
	if s.ExpiresIn != 129600 || s.RefreshExpires != 31540000 || !s.InternalClient || s.Country != "DK" {
		t.Errorf("the other fields decoded wrongly: %+v", struct {
			ExpiresIn, RefreshExpires int
			InternalClient            bool
			Country                   string
		}{s.ExpiresIn, s.RefreshExpires, s.InternalClient, s.Country})
	}
}

func TestSignInCanBeStoredAsJSON(t *testing.T) {
	var s SignIn
	if err := json.Unmarshal([]byte(tokenAnswer), &s); err != nil {
		t.Fatal(err)
	}
	stored, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var back SignIn
	if err := json.Unmarshal(stored, &back); err != nil {
		t.Fatal(err)
	}
	if back.AccessToken != s.AccessToken || back.RefreshToken != s.RefreshToken || !back.ExpiresAt.Equal(s.ExpiresAt) ||
		!back.RefreshExpiresAt.Equal(s.RefreshExpiresAt) || back.AccountID != s.AccountID || back.DisplayName != s.DisplayName {
		t.Errorf("the sign-in read back differs: %#v", back)
	}
}

func TestSignInDoesNotPrintItsTokens(t *testing.T) {
	s := testSignIn()
	for _, format := range []string{"%v", "%+v", "%s", "%#v"} {
		out := fmt.Sprintf(format, s)
		if strings.Contains(out, s.AccessToken) || strings.Contains(out, s.RefreshToken) {
			t.Errorf("%s prints a token: %s", format, out)
		}
	}
}

func TestRefusedSignIns(t *testing.T) {
	tests := []struct {
		name    string
		status  int
		code    string
		numeric int
		want    error
		call    func(c *Client) error
	}{
		{
			name: "a code Epic does not know", status: 400,
			code: "errors.com.epicgames.account.oauth.authorization_code_not_found", numeric: 18059,
			want: ErrCodeRefused,
			call: func(c *Client) error { _, err := c.SignIn(context.Background(), "x"); return err },
		},
		{
			name: "a refresh token Epic no longer accepts", status: 400,
			code: "errors.com.epicgames.account.auth_token.invalid_refresh_token", numeric: 18036,
			want: ErrSignInAgain,
			call: func(c *Client) error { _, err := c.Renew(context.Background(), testSignIn()); return err },
		},
		{
			name: "an account that must accept something first", status: 400,
			code: "errors.com.epicgames.oauth.corrective_action_required",
			want: ErrCorrectiveAction,
			call: func(c *Client) error { _, err := c.Renew(context.Background(), testSignIn()); return err },
		},
	}
	all := []error{ErrCodeRefused, ErrSignInAgain, ErrCorrectiveAction, ErrUnreachable, ErrRateLimited, ErrUnexpectedAnswer}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, _ := newFake(t, func(w http.ResponseWriter, r request) {
				epicError(w, tt.status, tt.code, tt.numeric, "Sorry")
			})
			err := tt.call(c)
			for _, kind := range all {
				if got, want := errors.Is(err, kind), kind == tt.want; got != want {
					t.Errorf("errors.Is(err, %q) = %v, want %v", kind, got, want)
				}
			}
			var e *Error
			if !errors.As(err, &e) {
				t.Fatalf("the error is a %T, want an *Error", err)
			}
			if e.Service != ServiceAccount || e.Status != tt.status || e.Code != tt.code || e.NumericCode != tt.numeric || e.Message != "Sorry" {
				t.Errorf("the error does not say what Epic answered: %+v", e)
			}
		})
	}
}

func TestRenewSendsTheRefreshToken(t *testing.T) {
	c, f := newFake(t, func(w http.ResponseWriter, r request) {
		answer(w, http.StatusOK, tokenAnswer)
	})
	renewed, err := c.Renew(context.Background(), testSignIn())
	if err != nil {
		t.Fatal(err)
	}
	form := f.seen()[0].form(t)
	for key, want := range map[string]string{"grant_type": "refresh_token", "refresh_token": "refresh-1", "token_type": "eg1"} {
		if got := form.Get(key); got != want {
			t.Errorf("form %s = %q, want %q", key, got, want)
		}
	}
	if renewed.AccessToken != "access-2" || renewed.RefreshToken != "refresh-2" {
		t.Errorf("the renewed sign-in is not the one Epic gave: %#v", renewed)
	}
}

func TestFreshRenewsOnlyWhenTheAccessTokenIsRunningOut(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		name        string
		expiresIn   time.Duration
		wantRenewed bool
	}{
		{"good for hours", 5 * time.Hour, false},
		{"just outside the margin", 31 * time.Minute, false},
		{"inside the margin", 29 * time.Minute, true},
		{"expired", -time.Hour, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, f := newFake(t, func(w http.ResponseWriter, r request) {
				answer(w, http.StatusOK, tokenAnswer)
			})
			c.now = func() time.Time { return now }
			s := testSignIn()
			s.ExpiresAt = now.Add(tt.expiresIn)

			fresh, renewed, err := c.Fresh(context.Background(), s)
			if err != nil {
				t.Fatal(err)
			}
			if renewed != tt.wantRenewed {
				t.Errorf("renewed = %v, want %v", renewed, tt.wantRenewed)
			}
			if got := len(f.seen()); (got == 1) != tt.wantRenewed {
				t.Errorf("%d requests were made", got)
			}
			wantToken := "access-1"
			if tt.wantRenewed {
				wantToken = "access-2"
			}
			if fresh.AccessToken != wantToken {
				t.Errorf("the sign-in returned has access token %q, want %q", fresh.AccessToken, wantToken)
			}
		})
	}
}

func TestFreshKeepsTheSignInWhenRenewingFails(t *testing.T) {
	c, _ := newFake(t, func(w http.ResponseWriter, r request) {
		epicError(w, 400, "errors.com.epicgames.account.auth_token.invalid_refresh_token", 18036, "Sorry")
	})
	s := testSignIn()
	s.ExpiresAt = time.Now().Add(-time.Hour)
	got, renewed, err := c.Fresh(context.Background(), s)
	if !errors.Is(err, ErrSignInAgain) || renewed {
		t.Fatalf("renewed = %v, err = %v", renewed, err)
	}
	if got.AccessToken != s.AccessToken {
		t.Errorf("the sign-in returned is not the one passed in")
	}
}

func TestVerify(t *testing.T) {
	c, f := newFake(t, func(w http.ResponseWriter, r request) {
		answer(w, http.StatusOK, `{"token":"access-1","session_id":"s","account_id":"account-1","display_name":"Player One",
			"expires_at":"2026-01-03T03:04:05.678Z","expires_in":100,"token_type":"bearer","client_id":"c",
			"internal_client":true,"client_service":"launcher","scope":[],"app":"launcher","in_app_id":"account-1",
			"product_id":"p","application_id":"a","acr":"x","auth_time":"2026-01-01T15:04:05.678Z","auth_method":"authorization_code"}`)
	})
	v, err := c.Verify(context.Background(), testSignIn())
	if err != nil {
		t.Fatal(err)
	}
	r := f.seen()[0]
	if r.Method != http.MethodGet || r.Path != "/account/api/oauth/verify" || r.Header.Get("Authorization") != "bearer access-1" {
		t.Errorf("request was %s %s with Authorization %q", r.Method, r.Path, r.Header.Get("Authorization"))
	}
	if v.AccountID != "account-1" || v.DisplayName != "Player One" || v.AuthMethod != "authorization_code" || v.ExpiresIn != 100 {
		t.Errorf("the verification decoded wrongly: %+v", v)
	}
}

func TestAuthorizationCodeAddresses(t *testing.T) {
	c, err := New(http.DefaultClient)
	if err != nil {
		t.Fatal(err)
	}
	const code = "https://www.epicgames.com/id/api/redirect?clientId=34a02cf8f4414e29b15921876da36f9a&responseType=code"
	if got := c.AuthorizationCodeURL(); got != code {
		t.Errorf("AuthorizationCodeURL = %q, want %q", got, code)
	}
	const login = "https://www.epicgames.com/id/login?redirectUrl=https%3A%2F%2Fwww.epicgames.com%2Fid%2Fapi%2Fredirect%3FclientId%3D34a02cf8f4414e29b15921876da36f9a%26responseType%3Dcode"
	if got := c.LoginURL(); got != login {
		t.Errorf("LoginURL = %q, want %q", got, login)
	}
}

func TestIdentityCanBeReplaced(t *testing.T) {
	c, f := newFake(t, func(w http.ResponseWriter, r request) {
		if r.Path == "/graphql" {
			answer(w, http.StatusOK, `{"data":{"Account":{"myAccount":{"id":"account-1"}}}}`)
			return
		}
		answer(w, http.StatusOK, tokenAnswer)
	}, WithIdentity(Identity{ClientID: "my-id", ClientSecret: "my-secret", UserAgent: "ua/1", StoreUserAgent: "store-ua/1"}))

	if _, err := c.SignIn(context.Background(), "code"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.MyAccount(context.Background(), testSignIn()); err != nil {
		t.Fatal(err)
	}
	seen := f.seen()
	if got, want := seen[0].Header.Get("Authorization"), "Basic "+base64.StdEncoding.EncodeToString([]byte("my-id:my-secret")); got != want {
		t.Errorf("Authorization = %q, want %q", got, want)
	}
	if got := seen[0].Header.Get("User-Agent"); got != "ua/1" {
		t.Errorf("the account service got User-Agent %q", got)
	}
	if got := seen[1].Header.Get("User-Agent"); got != "store-ua/1" {
		t.Errorf("the store got User-Agent %q", got)
	}
	if !strings.Contains(c.AuthorizationCodeURL(), "clientId=my-id") {
		t.Errorf("AuthorizationCodeURL does not use the replaced client id: %s", c.AuthorizationCodeURL())
	}
}

func TestNewNeedsAnHTTPClient(t *testing.T) {
	if _, err := New(nil); err == nil {
		t.Error("New(nil) gave no error")
	}
}
