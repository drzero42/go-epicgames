package epicgames

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"
	"time"
)

// Asset is one thing the account can install on a platform, as the launcher
// service lists it.
type Asset struct {
	AppName       string `json:"appName"`
	Namespace     string `json:"namespace"`
	CatalogItemID string `json:"catalogItemId"`
	BuildVersion  string `json:"buildVersion"`
	AssetID       string `json:"assetId"`
	LabelName     string `json:"labelName"`
	// Metadata, SidecarRvn and SdMetaHash are on some assets only.
	Metadata   *AssetMetadata `json:"metadata,omitempty"`
	SidecarRvn *int           `json:"sidecarRvn,omitempty"`
	SdMetaHash string         `json:"sdMetaHash,omitempty"`

	// Raw is the record as Epic sent it.
	Raw json.RawMessage `json:"-"`
}

// AssetMetadata is the metadata of an [Asset].
type AssetMetadata struct {
	InstallationPoolID  string `json:"installationPoolId,omitempty"`
	UpdateType          string `json:"update_type,omitempty"`
	HasDependencyConfig *bool  `json:"hasDependencyConfig,omitempty"`
}

// LauncherAssets lists what the account can install on a platform, such as
// "Windows", "Win32" or "Mac", in one request. It holds less than
// [Client.Library]: nothing for another platform and nothing that has no
// build to install.
//
// A platform the account has nothing for, or one that does not exist, gives
// an empty list and no error.
func (c *Client) LauncherAssets(ctx context.Context, s SignIn, platform string) ([]Asset, error) {
	r := call{
		service: ServiceLauncher,
		name:    "launcher assets",
		url:     c.endpoints.Launcher + "/launcher/api/public/assets/" + url.PathEscape(platform) + "?label=Live",
		signIn:  s,
		needs:   needsSignIn,
	}
	body, err := c.send(ctx, get(r))
	if err != nil {
		return nil, err
	}
	return decodeList(r, body, func(a *Asset, raw json.RawMessage) { a.Raw = raw })
}

// LibraryRecord is one record of the account's library, as the library
// service gives it. The same namespace and catalog item id can come in more
// than one record, with different acquisition dates.
type LibraryRecord struct {
	Namespace     string `json:"namespace"`
	CatalogItemID string `json:"catalogItemId"`
	// AppName is the name a launcher starts the thing by.
	AppName     string `json:"appName"`
	ProductID   string `json:"productId"`
	SandboxName string `json:"sandboxName"`
	SandboxType string `json:"sandboxType"`
	RecordType  string `json:"recordType"`
	// AcquisitionDate is when the account got the thing.
	AcquisitionDate time.Time `json:"acquisitionDate"`
	// AvailableDate is on a few records only.
	AvailableDate *time.Time          `json:"availableDate,omitempty"`
	Dependencies  []LibraryDependency `json:"dependencies"`
	Country       string              `json:"country"`
	// Platform lists the platforms the record is for: "Windows", "Win32",
	// "Mac", "Android" and "iOS" have been seen.
	Platform []string `json:"platform"`

	// Raw is the record as Epic sent it.
	Raw json.RawMessage `json:"-"`
}

// LibraryDependency is an entry of a library record's dependencies.
type LibraryDependency struct {
	Namespace     string `json:"namespace"`
	CatalogItemID string `json:"catalogItemId"`
}

// LibraryParams narrows what the library service lists. The zero value asks
// for everything.
type LibraryParams struct {
	// IncludeNamespace asks for one namespace's records only.
	IncludeNamespace string
	// ExcludeNamespace asks for every record but one namespace's.
	ExcludeNamespace string
	// Platform asks for the records that have this platform in their list.
	Platform string
	// Limit asks for smaller pages. Epic does not treat it as an exact
	// count, and above 100 it makes no difference.
	Limit int
}

// LibraryPage is one page of the library.
type LibraryPage struct {
	Records []LibraryRecord
	// NextCursor asks for the page after this one. It is empty on the last.
	NextCursor string
	StateToken string
}

// libraryItems is the name of the library's calls, by the page and whole.
const libraryItems = "library items"

// LibraryPage reads one page of the account's library: the first when
// cursor is empty, otherwise the one the cursor of the page before leads to.
func (c *Client) LibraryPage(ctx context.Context, s SignIn, p LibraryParams, cursor string) (LibraryPage, error) {
	// Without includeMetadata the answer has no cursor, and the pages after
	// the first cannot be reached.
	q := url.Values{"includeMetadata": {"true"}}
	if p.IncludeNamespace != "" {
		q.Set("includeNs", p.IncludeNamespace)
	}
	if p.ExcludeNamespace != "" {
		q.Set("excludeNs", p.ExcludeNamespace)
	}
	if p.Platform != "" {
		q.Set("platform", p.Platform)
	}
	if p.Limit > 0 {
		q.Set("limit", strconv.Itoa(p.Limit))
	}
	if cursor != "" {
		q.Set("cursor", cursor)
	}
	r := call{
		service: ServiceLibrary,
		name:    libraryItems,
		url:     c.endpoints.Library + "/library/api/public/items?" + q.Encode(),
		signIn:  s,
		needs:   needsSignIn,
	}
	var doc struct {
		Records          []json.RawMessage `json:"records"`
		ResponseMetadata struct {
			NextCursor string `json:"nextCursor"`
			StateToken string `json:"stateToken"`
		} `json:"responseMetadata"`
	}
	if err := c.getJSON(ctx, r, &doc); err != nil {
		return LibraryPage{}, err
	}
	records, err := decodeRecords(r, doc.Records, func(l *LibraryRecord, raw json.RawMessage) { l.Raw = raw })
	if err != nil {
		return LibraryPage{}, err
	}
	return LibraryPage{
		Records:    records,
		NextCursor: doc.ResponseMetadata.NextCursor,
		StateToken: doc.ResponseMetadata.StateToken,
	}, nil
}

// Library reads the account's whole library, page by page. It is the widest
// of the lists, though not everything an account owns is in it: an add-on
// with nothing to install can show only among the [Client.Entitlements].
//
// When a page fails, the records of the pages before it are returned with
// the error.
func (c *Client) Library(ctx context.Context, s SignIn, p LibraryParams) ([]LibraryRecord, error) {
	return follow(ServiceLibrary, libraryItems, func(cursor string) ([]LibraryRecord, string, error) {
		page, err := c.LibraryPage(ctx, s, p, cursor)
		return page.Records, page.NextCursor, err
	})
}

// Entitlement is one right the account holds, as the entitlement service
// gives it. Its CatalogItemID names an item of the catalog's audience kind,
// not the item a library record names, so an entitlement matches the library
// by namespace only.
type Entitlement struct {
	ID               string    `json:"id"`
	EntitlementName  string    `json:"entitlementName"`
	Namespace        string    `json:"namespace"`
	CatalogItemID    string    `json:"catalogItemId"`
	AccountID        string    `json:"accountId"`
	IdentityID       string    `json:"identityId"`
	EntitlementType  string    `json:"entitlementType"`
	GrantDate        time.Time `json:"grantDate"`
	Consumable       bool      `json:"consumable"`
	Status           string    `json:"status"`
	Active           bool      `json:"active"`
	UseCount         int       `json:"useCount"`
	OriginalUseCount int       `json:"originalUseCount"`
	PlatformType     string    `json:"platformType"`
	Created          time.Time `json:"created"`
	Updated          time.Time `json:"updated"`
	GroupEntitlement bool      `json:"groupEntitlement"`
	ReadFromCache    bool      `json:"readFromCache"`
	// Country is on most records and Store on about half.
	Country string `json:"country,omitempty"`
	Store   string `json:"store,omitempty"`

	// Raw is the record as Epic sent it.
	Raw json.RawMessage `json:"-"`
}

// entitlementsPerRequest is how many entitlements one request asks for.
const entitlementsPerRequest = 1000

// EntitlementsPage reads count of the account's entitlements, starting at
// number start, counted from 0. A page shorter than count is the last.
//
// The account is the one the sign-in's AccountID names: a sign-in without
// one fails with an error that is [ErrUnauthorized], without asking Epic.
func (c *Client) EntitlementsPage(ctx context.Context, s SignIn, start, count int) ([]Entitlement, error) {
	q := url.Values{"start": {strconv.Itoa(start)}, "count": {strconv.Itoa(count)}}
	r := call{
		service: ServiceEntitlement,
		name:    "entitlements",
		url: c.endpoints.Entitlement + "/entitlement/api/account/" + url.PathEscape(s.AccountID) +
			"/entitlements?" + q.Encode(),
		signIn: s,
		needs:  needsAccountID,
	}
	body, err := c.send(ctx, get(r))
	if err != nil {
		return nil, err
	}
	return decodeList(r, body, func(e *Entitlement, raw json.RawMessage) { e.Raw = raw })
}

// Entitlements reads all the account's entitlements, a thousand a request.
// It needs the sign-in's AccountID, as [Client.EntitlementsPage] does.
//
// When a request fails, the entitlements of the requests before it are
// returned with the error.
func (c *Client) Entitlements(ctx context.Context, s SignIn) ([]Entitlement, error) {
	var all []Entitlement
	for {
		page, err := c.EntitlementsPage(ctx, s, len(all), entitlementsPerRequest)
		if err != nil {
			return all, err
		}
		all = append(all, page...)
		if len(page) < entitlementsPerRequest {
			return all, nil
		}
	}
}

// Playtime is how long the account has played one game.
type Playtime struct {
	AccountID string `json:"accountId"`
	// ArtifactID is the game's AppName in the library.
	ArtifactID string `json:"artifactId"`
	// TotalTime is in seconds. Epic counts only play started from its own
	// launcher.
	TotalTime int64 `json:"totalTime"`

	// Raw is the record as Epic sent it.
	Raw json.RawMessage `json:"-"`
}

// Duration is TotalTime as a [time.Duration].
func (p Playtime) Duration() time.Duration { return time.Duration(p.TotalTime) * time.Second }

// Playtime reads how long the account has played each game, in one request.
// Only games that have been played are listed.
//
// The account is the one the sign-in's AccountID names: a sign-in without
// one fails with an error that is [ErrUnauthorized], without asking Epic.
func (c *Client) Playtime(ctx context.Context, s SignIn) ([]Playtime, error) {
	r := call{
		service: ServiceLibrary,
		name:    "hours played",
		url:     c.endpoints.Library + "/library/api/public/playtime/account/" + url.PathEscape(s.AccountID) + "/all",
		signIn:  s,
		needs:   needsAccountID,
	}
	body, err := c.send(ctx, get(r))
	if err != nil {
		return nil, err
	}
	return decodeList(r, body, func(p *Playtime, raw json.RawMessage) { p.Raw = raw })
}
