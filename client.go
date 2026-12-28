package epicgames

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"
)

// Service names one of Epic's services. It says where an error came from and
// which service a pace applies to.
type Service string

// Epic's services, as this client calls them.
const (
	ServiceAccount     Service = "account"
	ServiceLauncher    Service = "launcher"
	ServiceLibrary     Service = "library"
	ServiceEntitlement Service = "entitlement"
	ServiceCatalog     Service = "catalog"
	ServiceStore       Service = "store"
)

// Identity is what the client presents itself as. Epic's services answer the
// Epic Games Launcher, so the default is the launcher's own identity.
//
// A sign-in belongs to the client id it was made with: it can only be renewed
// with the same id and secret.
type Identity struct {
	ClientID     string
	ClientSecret string
	// UserAgent is sent to every service but the store.
	UserAgent string
	// StoreUserAgent is sent to the store's GraphQL service, which refuses
	// some user-agents the other services accept.
	StoreUserAgent string
}

// LauncherIdentity returns the Epic Games Launcher's identity, which is what
// a [Client] uses unless [WithIdentity] says otherwise. The id and secret are
// not a player's secret: they identify Epic's own launcher.
func LauncherIdentity() Identity {
	return Identity{ //nolint:gosec // The launcher's public client secret, not a player's.
		ClientID:       "34a02cf8f4414e29b15921876da36f9a",
		ClientSecret:   "daafbccc737745039dffe53d94fc76cf",
		UserAgent:      "UELauncher/11.0.1-14907503+++Portal+Release-Live Windows/10.0.19041.1.256.64bit",
		StoreUserAgent: "EpicGamesLauncher/14.0.8-22004686+++Portal+Release-Live",
	}
}

// Endpoints are the addresses of Epic's services: scheme and host, with no
// trailing slash, except Store, which is the whole address of the GraphQL
// service.
type Endpoints struct {
	Account     string
	Launcher    string
	Library     string
	Entitlement string
	Catalog     string
	Store       string
	// Web is Epic's website, where a player gets an authorization code.
	Web string
}

// DefaultEndpoints returns the addresses a [Client] uses unless
// [WithEndpoints] says otherwise.
func DefaultEndpoints() Endpoints {
	return Endpoints{
		Account:     "https://account-public-service-prod03.ol.epicgames.com",
		Launcher:    "https://launcher-public-service-prod06.ol.epicgames.com",
		Library:     "https://library-service.live.use1a.on.epicgames.com",
		Entitlement: "https://entitlement-public-service-prod08.ol.epicgames.com",
		Catalog:     "https://catalog-public-service-prod06.ol.epicgames.com",
		Store:       "https://launcher.store.epicgames.com/graphql",
		Web:         "https://www.epicgames.com",
	}
}

// The defaults a Client is made with.
const (
	defaultPace        = 150 * time.Millisecond
	defaultStorePace   = time.Second
	defaultPatience    = 2 * time.Minute
	defaultFreshMargin = 30 * time.Minute
)

// Client calls Epic's services. It holds how to call them and nothing about
// a player: every call is given the sign-in to use. A Client is safe for use
// by several goroutines, which then share its pace.
type Client struct {
	http        *http.Client
	identity    Identity
	endpoints   Endpoints
	patience    time.Duration
	freshMargin time.Duration

	pacers map[Service]*pacer

	// now and sleep are replaced in tests.
	now   func() time.Time
	sleep func(ctx context.Context, d time.Duration) error
}

// Option changes how a [Client] is made.
type Option func(*Client)

// WithIdentity replaces the launcher identity, for when Epic stops accepting
// the one built in. Fields left empty keep their default.
func WithIdentity(id Identity) Option {
	return func(c *Client) {
		if id.ClientID != "" {
			c.identity.ClientID = id.ClientID
		}
		if id.ClientSecret != "" {
			c.identity.ClientSecret = id.ClientSecret
		}
		if id.UserAgent != "" {
			c.identity.UserAgent = id.UserAgent
		}
		if id.StoreUserAgent != "" {
			c.identity.StoreUserAgent = id.StoreUserAgent
		}
	}
}

// WithEndpoints replaces the addresses of Epic's services, for when Epic
// moves one. Fields left empty keep their default.
func WithEndpoints(e Endpoints) Option {
	return func(c *Client) {
		for _, f := range []struct{ to, from *string }{
			{&c.endpoints.Account, &e.Account},
			{&c.endpoints.Launcher, &e.Launcher},
			{&c.endpoints.Library, &e.Library},
			{&c.endpoints.Entitlement, &e.Entitlement},
			{&c.endpoints.Catalog, &e.Catalog},
			{&c.endpoints.Store, &e.Store},
			{&c.endpoints.Web, &e.Web},
		} {
			if *f.from != "" {
				*f.to = *f.from
			}
		}
	}
}

// WithPace sets the shortest time between the starts of two requests to one
// service. The default is one request a second to the store and one every
// 150 milliseconds to each of the others. Zero means no pause.
func WithPace(s Service, interval time.Duration) Option {
	return func(c *Client) {
		if p, ok := c.pacers[s]; ok && interval >= 0 {
			p.interval = interval
		}
	}
}

// WithRateLimitPatience sets how long one request may wait, in all, for Epic
// to lift a rate limit before the call fails with a [*RateLimitError]. The
// default is two minutes. Zero means a rate limit fails the call at once.
// The context given to a call bounds the waiting as well.
func WithRateLimitPatience(d time.Duration) Option {
	return func(c *Client) {
		if d >= 0 {
			c.patience = d
		}
	}
}

// WithFreshMargin sets how long before its access token expires
// [Client.Fresh] renews a sign-in. The default is 30 minutes: longer than a
// sync should take.
func WithFreshMargin(d time.Duration) Option {
	return func(c *Client) {
		if d >= 0 {
			c.freshMargin = d
		}
	}
}

// New makes a Client that sends every request through httpClient. The Client
// adds no transport, timeout or retry of its own to it.
func New(httpClient *http.Client, opts ...Option) (*Client, error) {
	if httpClient == nil {
		return nil, errors.New("epicgames: New needs an *http.Client")
	}
	c := &Client{
		http:        httpClient,
		identity:    LauncherIdentity(),
		endpoints:   DefaultEndpoints(),
		patience:    defaultPatience,
		freshMargin: defaultFreshMargin,
		pacers: map[Service]*pacer{
			ServiceAccount:     {interval: defaultPace},
			ServiceLauncher:    {interval: defaultPace},
			ServiceLibrary:     {interval: defaultPace},
			ServiceEntitlement: {interval: defaultPace},
			ServiceCatalog:     {interval: defaultPace},
			ServiceStore:       {interval: defaultStorePace},
		},
		now:   time.Now,
		sleep: sleep,
	}
	for _, opt := range opts {
		opt(c)
	}
	return c, nil
}

// pacer spaces out the requests to one service.
type pacer struct {
	interval time.Duration

	mu   sync.Mutex
	next time.Time // the earliest the next request may start
}

// reserve returns how long the caller must wait before its request, and
// books the slot after it.
func (p *pacer) reserve(now time.Time) time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	start := now
	if p.next.After(start) {
		start = p.next
	}
	p.next = start.Add(p.interval)
	return start.Sub(now)
}

// hold keeps every request to the service back until at least t.
func (p *pacer) hold(t time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if t.After(p.next) {
		p.next = t
	}
}

// sleep waits for d or until ctx is done.
func sleep(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
