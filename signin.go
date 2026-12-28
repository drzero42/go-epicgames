package epicgames

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/url"
	"time"
)

// SignIn is a player's sign-in, as Epic gives it. It is a secret: whoever
// holds it reads the player's account. The caller stores it and passes it to
// every call; its JSON form is Epic's own, so it can be stored by marshalling
// it and read back by unmarshalling.
//
// The zero SignIn is no sign-in. A call that needs none, and says so, can be
// given it; any other call given it fails with an error that is
// [ErrUnauthorized], without asking Epic.
type SignIn struct {
	// AccessToken is sent with every call. It works until ExpiresAt.
	AccessToken string    `json:"access_token"`
	ExpiresIn   int       `json:"expires_in"`
	ExpiresAt   time.Time `json:"expires_at"`
	TokenType   string    `json:"token_type"`
	// RefreshToken renews the sign-in. It works until RefreshExpiresAt.
	RefreshToken     string    `json:"refresh_token"`
	RefreshExpires   int       `json:"refresh_expires"`
	RefreshExpiresAt time.Time `json:"refresh_expires_at"`
	// AccountID and DisplayName say whose sign-in it is.
	AccountID   string `json:"account_id"`
	DisplayName string `json:"displayName"`

	ClientID       string    `json:"client_id"`
	InternalClient bool      `json:"internal_client"`
	ClientService  string    `json:"client_service"`
	Scope          []string  `json:"scope"`
	App            string    `json:"app"`
	InAppID        string    `json:"in_app_id"`
	ProductID      string    `json:"product_id"`
	ApplicationID  string    `json:"application_id"`
	ACR            string    `json:"acr"`
	AuthTime       time.Time `json:"auth_time"`
	Country        string    `json:"country"`
}

// String describes the sign-in without its tokens, so that printing one does
// not leak it.
func (s SignIn) String() string {
	if s.AccessToken == "" && s.RefreshToken == "" {
		return "no sign-in"
	}
	return fmt.Sprintf("sign-in of %s, access until %s, renewable until %s",
		s.DisplayName, s.ExpiresAt.Format(time.RFC3339), s.RefreshExpiresAt.Format(time.RFC3339))
}

// GoString is [SignIn.String]: %#v does not print the tokens either.
func (s SignIn) GoString() string { return "epicgames.SignIn{" + s.String() + "}" }

// AuthorizationCodeURL is the address a player opens, in a browser where
// they are signed in to Epic, to get an authorization code: Epic answers
// with a JSON document whose authorizationCode is the code.
func (c *Client) AuthorizationCodeURL() string {
	q := url.Values{"clientId": {c.identity.ClientID}, "responseType": {"code"}}
	return c.endpoints.Web + "/id/api/redirect?" + q.Encode()
}

// LoginURL is the address of Epic's login page, set to go on to
// [Client.AuthorizationCodeURL] once the player has signed in.
func (c *Client) LoginURL() string {
	q := url.Values{"redirectUrl": {c.AuthorizationCodeURL()}}
	return c.endpoints.Web + "/id/login?" + q.Encode()
}

// SignIn exchanges an authorization code for a sign-in. A code works once
// and for a short time.
//
// A code Epic does not know, which includes one that has been used, fails
// with an error that is [ErrCodeRefused]. An account Epic wants something
// from first fails with [ErrCorrectiveAction].
func (c *Client) SignIn(ctx context.Context, code string) (SignIn, error) {
	return c.token(ctx, "sign in", url.Values{
		"grant_type": {"authorization_code"},
		"code":       {code},
		"token_type": {"eg1"},
	})
}

// Renew exchanges a sign-in's refresh token for a new sign-in, which
// replaces the old one whole: store it before using it.
//
// Epic does not end the old sign-in when it renews one, so renewing twice
// from one stored sign-in is not refused. A refresh token Epic no longer
// accepts fails with an error that is [ErrSignInAgain], and so does a sign-in
// without one, which is not sent to Epic.
func (c *Client) Renew(ctx context.Context, s SignIn) (SignIn, error) {
	if s.RefreshToken == "" {
		return SignIn{}, &notSentError{call: "renew the sign-in", why: "the sign-in has no refresh token", kind: ErrSignInAgain}
	}
	return c.token(ctx, "renew the sign-in", url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {s.RefreshToken},
		"token_type":    {"eg1"},
	})
}

// Fresh returns a sign-in whose access token is good for a while yet: s
// itself, or s renewed when its access token has expired or is about to
// (see [WithFreshMargin]). renewed says which. A caller starts a sync with
// it and stores the sign-in when renewed is true, before going on.
func (c *Client) Fresh(ctx context.Context, s SignIn) (fresh SignIn, renewed bool, err error) {
	if s.ExpiresAt.After(c.now().Add(c.freshMargin)) {
		return s, false, nil
	}
	fresh, err = c.Renew(ctx, s)
	if err != nil {
		return s, false, err
	}
	return fresh, true, nil
}

func (c *Client) token(ctx context.Context, name string, form url.Values) (SignIn, error) {
	basic := base64.StdEncoding.EncodeToString([]byte(c.identity.ClientID + ":" + c.identity.ClientSecret))
	r := call{
		service:     ServiceAccount,
		name:        name,
		method:      http.MethodPost,
		url:         c.endpoints.Account + "/account/api/oauth/token",
		auth:        "Basic " + basic,
		contentType: "application/x-www-form-urlencoded",
		body:        []byte(form.Encode()),
	}
	body, err := c.send(ctx, r)
	if err != nil {
		return SignIn{}, err
	}
	var s SignIn
	if err := decode(r, body, &s); err != nil {
		return SignIn{}, err
	}
	return s, nil
}

// Verification is what Epic says about an access token that is good.
type Verification struct {
	// Token is the access token itself.
	Token       string    `json:"token"`
	SessionID   string    `json:"session_id"`
	AccountID   string    `json:"account_id"`
	DisplayName string    `json:"display_name"`
	ExpiresIn   int       `json:"expires_in"`
	ExpiresAt   time.Time `json:"expires_at"`
	TokenType   string    `json:"token_type"`

	ClientID       string    `json:"client_id"`
	InternalClient bool      `json:"internal_client"`
	ClientService  string    `json:"client_service"`
	Scope          []string  `json:"scope"`
	App            string    `json:"app"`
	InAppID        string    `json:"in_app_id"`
	ProductID      string    `json:"product_id"`
	ApplicationID  string    `json:"application_id"`
	ACR            string    `json:"acr"`
	AuthTime       time.Time `json:"auth_time"`
	AuthMethod     string    `json:"auth_method"`
}

// Verify asks Epic whether the sign-in's access token is good, and what it
// is for.
func (c *Client) Verify(ctx context.Context, s SignIn) (Verification, error) {
	const name = "check the sign-in"
	if err := signedIn(s, name); err != nil {
		return Verification{}, err
	}
	var v Verification
	err := c.getJSON(ctx, call{
		service: ServiceAccount,
		name:    name,
		url:     c.endpoints.Account + "/account/api/oauth/verify",
		auth:    bearer(s),
	}, &v)
	if err != nil {
		return Verification{}, err
	}
	return v, nil
}

// signedIn fails a call that needs a sign-in when it is given one without an
// access token, such as the zero SignIn. Epic refuses such a call or, worse,
// answers it with nothing, so it is not sent.
func signedIn(s SignIn, name string) error {
	if s.AccessToken != "" {
		return nil
	}
	return &notSentError{call: name, why: "it needs a sign-in and was given none", kind: ErrUnauthorized}
}

// notSentError is a call the client did not send to Epic, because the
// sign-in it was given cannot work. It is of the kind Epic's own refusal
// would have been.
type notSentError struct {
	call, why string
	kind      Sentinel
}

func (e *notSentError) Error() string { return "epicgames: " + e.call + ": not sent to Epic: " + e.why }

// Is reports whether target is the kind of refusal the call would have met.
func (e *notSentError) Is(target error) bool { return target == e.kind }
