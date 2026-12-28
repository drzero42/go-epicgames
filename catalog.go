package epicgames

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"
	"time"
)

// CatalogItem is the catalog's description of a thing: a game, a DLC, or an
// item of another kind, such as the audience items entitlements name.
type CatalogItem struct {
	ID              string `json:"id"`
	Namespace       string `json:"namespace"`
	Title           string `json:"title"`
	Description     string `json:"description"`
	LongDescription string `json:"longDescription,omitempty"`
	Developer       string `json:"developer"`
	DeveloperID     string `json:"developerId"`
	ItemType        string `json:"itemType"`
	Status          string `json:"status"`
	EntitlementName string `json:"entitlementName"`
	EntitlementType string `json:"entitlementType"`
	ApplicationID   string `json:"applicationId,omitempty"`

	CreationDate     time.Time `json:"creationDate"`
	LastModifiedDate time.Time `json:"lastModifiedDate"`

	// Categories say what kind of thing it is: "games", "addons",
	// "applications", "audience" and so on.
	Categories []Category `json:"categories"`
	KeyImages  []KeyImage `json:"keyImages"`
	// ReleaseInfo holds the releases per platform. It is empty for a thing
	// with nothing to install.
	ReleaseInfo []ReleaseInfo `json:"releaseInfo"`
	// CustomAttributes are free-form details, by name: "FolderName",
	// "CanRunOffline", "ThirdPartyManagedApp" and many more.
	CustomAttributes map[string]CustomAttribute `json:"customAttributes"`
	// AgeGatings holds the age ratings by rating system: "PEGI", "ESRB",
	// "USK" and so on. It is empty on most items.
	AgeGatings map[string]AgeGating `json:"ageGatings"`

	EndOfSupport          bool     `json:"endOfSupport"`
	Unsearchable          bool     `json:"unsearchable"`
	RequiresSecureAccount *bool    `json:"requiresSecureAccount,omitempty"`
	SelfRefundable        *bool    `json:"selfRefundable,omitempty"`
	EULAIDs               []string `json:"eulaIds,omitempty"`
	TechnicalDetails      string   `json:"technicalDetails,omitempty"`
	LegalFooterText       string   `json:"legalFooterText,omitempty"`
	ESRBGameRatingValue   string   `json:"esrbGameRatingValue,omitempty"`

	// MainGameItem is the game a DLC belongs to: an item that has one is a
	// DLC. Epic gives it, and MainGameItemList, only when asked for main
	// game details.
	MainGameItem     *CatalogItem  `json:"mainGameItem,omitempty"`
	MainGameItemList []CatalogItem `json:"mainGameItemList,omitempty"`
	// DLCItemList holds, for a game, the other things of its namespace: its
	// DLC, but also audience items and other editions. Epic gives it only
	// when asked for DLC details.
	DLCItemList           []CatalogItem `json:"dlcItemList,omitempty"`
	DependedByDLCItemList []CatalogItem `json:"dependedByDlcItemList,omitempty"`

	// These have been seen only on items inside another item or an offer.
	UseCount             *int       `json:"useCount,omitempty"`
	EntitlementStartDate *time.Time `json:"entitlementStartDate,omitempty"`
	EntitlementEndDate   *time.Time `json:"entitlementEndDate,omitempty"`
	NsMajorItems         []string   `json:"nsMajorItems,omitempty"`
	NsDependsOnDLCItems  []string   `json:"nsDependsOnDlcItems,omitempty"`

	// Raw is the item as Epic sent it. It is set on the items a call
	// returns, not on the items inside them.
	Raw json.RawMessage `json:"-"`
}

// Category is one category of a catalog item or an offer.
type Category struct {
	Path string `json:"path"`
}

// KeyImage is one picture of a catalog item or an offer.
type KeyImage struct {
	// Type says what the picture is for: "DieselGameBox",
	// "DieselGameBoxTall", "Thumbnail" and so on.
	Type         string    `json:"type"`
	URL          string    `json:"url"`
	Alt          string    `json:"alt,omitempty"`
	Width        int       `json:"width"`
	Height       int       `json:"height"`
	Size         int64     `json:"size"`
	MD5          string    `json:"md5"`
	UploadedDate time.Time `json:"uploadedDate"`
}

// ReleaseInfo is one release of a catalog item.
type ReleaseInfo struct {
	ID string `json:"id"`
	// AppID is the AppName the library gives for the item.
	AppID     string     `json:"appId"`
	Platform  []string   `json:"platform"`
	DateAdded *time.Time `json:"dateAdded,omitempty"`
	// CompatibleApps has only been seen empty, so its entries are kept as
	// Epic sends them.
	CompatibleApps []json.RawMessage `json:"compatibleApps,omitempty"`
	ReleaseNote    string            `json:"releaseNote,omitempty"`
	VersionTitle   string            `json:"versionTitle,omitempty"`
}

// CustomAttribute is one of a catalog item's or an offer's free-form
// details.
type CustomAttribute struct {
	Type  string `json:"type"`
	Value string `json:"value"`
	// ObjValue is the JSON Epic sent, whatever its kind: usually a string,
	// quotes included, and sometimes an object. It has been seen on offers
	// only, and is empty when Epic's answer had no objValue.
	ObjValue json.RawMessage `json:"objValue,omitempty"`
}

// AgeGating is an age rating under one rating system.
type AgeGating struct {
	Title                   string `json:"title"`
	RatingSystem            string `json:"ratingSystem"`
	RatingSystemDescription string `json:"ratingSystemDescription"`
	GameRating              string `json:"gameRating"`
	AgeControl              int    `json:"ageControl"`
	Descriptor              string `json:"descriptor"`
	DescriptorIDs           []int  `json:"descriptorIds"`
	Element                 string `json:"element"`
	ElementIDs              []int  `json:"elementIds"`
	RatingImage             string `json:"ratingImage"`
	RectangularRatingImage  string `json:"rectangularRatingImage"`
	IsIARC                  bool   `json:"isIARC"`
	IsTrad                  bool   `json:"isTrad"`
}

// CatalogParams says how catalog items are asked for. The zero value asks
// for the items alone, in Epic's default language.
type CatalogParams struct {
	// Country and Locale choose the regional details and the language of
	// the texts, such as "US" and "en". Either may be left empty.
	Country string
	Locale  string
	// MainGameDetails asks for each DLC's game as MainGameItem. Without it
	// a DLC cannot be told from a game.
	MainGameDetails bool
	// DLCDetails asks for each game's DLCItemList. The items in it come
	// whole, so the answer for a game with many DLC is a hundred times the
	// size.
	DLCDetails bool
}

// maxCatalogURL is the longest address the client sends to the catalog.
// Epic answered one of 15,988 bytes and refused one of 16,708.
const maxCatalogURL = 12000

// CatalogItems reads the catalog's description of items of one namespace,
// by catalog item id, keyed by that id. An id the catalog does not have in
// that namespace is left out of the answer, by Epic and so here: a missing
// key is how the caller learns the catalog does not have it.
//
// The ids go in one request, or in several when they are more than an
// address holds, about three hundred. When a request fails, the items of the
// requests before it are returned with the error.
func (c *Client) CatalogItems(ctx context.Context, s SignIn, namespace string, ids []string, p CatalogParams) (map[string]CatalogItem, error) {
	if err := signedIn(s, "catalog items"); err != nil {
		return nil, err
	}
	q := url.Values{}
	if p.DLCDetails {
		q.Set("includeDLCDetails", "true")
	}
	if p.MainGameDetails {
		q.Set("includeMainGameDetails", "true")
	}
	if p.Country != "" {
		q.Set("country", p.Country)
	}
	if p.Locale != "" {
		q.Set("locale", p.Locale)
	}
	base := c.endpoints.Catalog + "/catalog/api/shared/namespace/" + url.PathEscape(namespace) + "/bulk/items?" + q.Encode()
	if len(q) > 0 {
		base += "&"
	}

	items := make(map[string]CatalogItem, len(ids))
	for len(ids) > 0 {
		address := base
		n := 0
		for n < len(ids) {
			next := "id=" + url.QueryEscape(ids[n])
			if n > 0 {
				next = "&" + next
				if len(address)+len(next) > maxCatalogURL {
					break
				}
			}
			address += next
			n++
		}
		ids = ids[n:]

		r := call{service: ServiceCatalog, name: "catalog items", url: address, auth: bearer(s)}
		var raws map[string]json.RawMessage
		if err := c.getJSON(ctx, r, &raws); err != nil {
			return items, err
		}
		for id, raw := range raws {
			var item CatalogItem
			if err := decode(r, raw, &item); err != nil {
				return items, err
			}
			item.Raw = raw
			items[id] = item
		}
	}
	return items, nil
}

// Offer is something the store sells in a namespace, as the catalog service
// gives it: a base game, an edition, a DLC, an add-on. It is what a store
// page shows, and a different thing from the catalog item an account owns.
type Offer struct {
	ID              string `json:"id"`
	Namespace       string `json:"namespace"`
	Title           string `json:"title"`
	Title4Sort      string `json:"title4Sort"`
	InternalName    string `json:"internalName"`
	Alias           string `json:"alias,omitempty"`
	Description     string `json:"description"`
	LongDescription string `json:"longDescription,omitempty"`
	// OfferType is "BASE_GAME", "EDITION", "DLC", "ADD_ON",
	// "IN_GAME_PURCHASE" or "OTHERS", as far as seen.
	OfferType      string `json:"offerType,omitempty"`
	Status         string `json:"status"`
	URLSlug        string `json:"urlSlug"`
	VisibilityType string `json:"visibilityType,omitempty"`

	Seller               Seller `json:"seller"`
	DeveloperDisplayName string `json:"developerDisplayName,omitempty"`
	PublisherDisplayName string `json:"publisherDisplayName,omitempty"`

	Categories       []Category                 `json:"categories"`
	KeyImages        []KeyImage                 `json:"keyImages"`
	CustomAttributes map[string]CustomAttribute `json:"customAttributes"`
	// Tags are the numbers of the store's tags.
	Tags               []int    `json:"tags"`
	SupportedPlatforms []string `json:"supportedPlatforms"`
	// Items lists what the offer grants. Every item seen there was of the
	// audience kind.
	Items []CatalogItem `json:"items"`

	CreationDate     time.Time  `json:"creationDate"`
	LastModifiedDate time.Time  `json:"lastModifiedDate"`
	EffectiveDate    time.Time  `json:"effectiveDate"`
	ViewableDate     *time.Time `json:"viewableDate,omitempty"`
	ReleaseDate      *time.Time `json:"releaseDate,omitempty"`
	PCReleaseDate    *time.Time `json:"pcReleaseDate,omitempty"`
	ExpiryDate       *time.Time `json:"expiryDate,omitempty"`
	// ApproximateReleasePlan is on some offers, often empty.
	ApproximateReleasePlan *ApproximateReleasePlan `json:"approximateReleasePlan,omitempty"`

	// The prices are whole numbers of the currency's smallest unit: 1999
	// for 19.99. CurrentPrice and Price are in CurrencyCode, the currency of
	// the country asked for, and do not follow a sale: what an offer costs
	// now comes from [Client.StorePrices]. BasePrice is in
	// BasePriceCurrencyCode whatever country was asked for.
	BasePrice             int64  `json:"basePrice"`
	BasePriceCurrencyCode string `json:"basePriceCurrencyCode"`
	CurrentPrice          int64  `json:"currentPrice"`
	Price                 int64  `json:"price"`
	RecurringPrice        int64  `json:"recurringPrice"`
	CurrencyCode          string `json:"currencyCode"`
	CurrencyDecimals      int    `json:"currencyDecimals"`
	VATIncluded           bool   `json:"vatIncluded"`
	PriceTier             string `json:"priceTier"`
	PriceCalculationMode  string `json:"priceCalculationMode,omitempty"`

	IsCodeRedemptionOnly bool  `json:"isCodeRedemptionOnly"`
	IsFeatured           bool  `json:"isFeatured"`
	Unsearchable         bool  `json:"unsearchable"`
	PrePurchase          *bool `json:"prePurchase,omitempty"`
	SelfRefundable       *bool `json:"selfRefundable,omitempty"`
	// PurchaseLimit is -1 on an offer without one.
	PurchaseLimit *int `json:"purchaseLimit,omitempty"`
	NumOfCodes    *int `json:"numOfCodes,omitempty"`
	FreeDays      int  `json:"freeDays"`

	AllowPurchaseForPartialOwned       bool   `json:"allowPurchaseForPartialOwned"`
	PartialItemPrerequisiteCheck       bool   `json:"partialItemPrerequisiteCheck"`
	FulfillToGroup                     bool   `json:"fulfillToGroup"`
	IgnoreOrder                        bool   `json:"ignoreOrder"`
	ShareRevenue                       bool   `json:"shareRevenue"`
	ShareRevenueWithUnderageAffiliates bool   `json:"shareRevenueWithUnderageAffiliates"`
	AssembleMode                       string `json:"assembleMode,omitempty"`
	UpgradeMode                        string `json:"upgradeMode"`
	FraudItemType                      string `json:"fraudItemType"`
	MerchantGroup                      string `json:"merchantGroup"`
	RefundType                         string `json:"refundType"`
	TaxSkuID                           string `json:"taxSkuId"`
	Recurrence                         string `json:"recurrence"`
	BillingCycle                       string `json:"billingCycle,omitempty"`
	MaxBillingCycles                   int    `json:"maxBillingCycles"`
	SubscriptionName                   string `json:"subscriptionName,omitempty"`
	ReleaseOffer                       string `json:"releaseOffer,omitempty"`
	TechnicalDetails                   string `json:"technicalDetails,omitempty"`
	LegalFooterText                    string `json:"legalFooterText,omitempty"`

	CountriesBlacklist   []string             `json:"countriesBlacklist,omitempty"`
	RoleNamesToGrant     []string             `json:"roleNamesToGrant,omitempty"`
	AllDependNsOfferIDs  []string             `json:"allDependNsOfferIds,omitempty"`
	SubOfferDependencies []SubOfferDependency `json:"subOfferDependencies,omitempty"`
	// These three have only been seen empty, so their entries are kept as
	// Epic sends them.
	ExternalLinks     []json.RawMessage `json:"externalLinks,omitempty"`
	PlatformBlacklist []json.RawMessage `json:"platformBlacklist,omitempty"`
	PlatformWhitelist []json.RawMessage `json:"platformWhitelist,omitempty"`

	// Raw is the offer as Epic sent it.
	Raw json.RawMessage `json:"-"`
}

// Seller is who sells an offer.
type Seller struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// ApproximateReleasePlan is an offer's release plan.
type ApproximateReleasePlan struct {
	ReleaseDateType string `json:"releaseDateType,omitempty"`
}

// SubOfferDependency is an offer another offer depends on.
type SubOfferDependency struct {
	NsOfferID         string `json:"nsOfferId"`
	ParticipationMode string `json:"participationMode"`
}

// OfferParams says how offers are asked for. The zero value gives prices in
// US dollars and texts in Epic's default language.
type OfferParams struct {
	// Country chooses the currency of CurrentPrice and Price, and Locale
	// the language of the texts.
	Country string
	Locale  string
}

// OfferPage is one page of a namespace's offers.
type OfferPage struct {
	Offers []Offer
	// Start and Count are what the page was asked with, and Total is how
	// many offers the namespace has.
	Start int
	Count int
	Total int
}

// offersPerRequest is how many offers one request asks for. Epic refuses
// 5000.
const offersPerRequest = 1000

// OffersPage reads count of a namespace's offers, starting at number start,
// counted from 0.
func (c *Client) OffersPage(ctx context.Context, s SignIn, namespace string, p OfferParams, start, count int) (OfferPage, error) {
	if err := signedIn(s, "offers"); err != nil {
		return OfferPage{}, err
	}
	q := url.Values{"start": {strconv.Itoa(start)}, "count": {strconv.Itoa(count)}}
	if p.Country != "" {
		q.Set("country", p.Country)
	}
	if p.Locale != "" {
		q.Set("locale", p.Locale)
	}
	r := call{
		service: ServiceCatalog,
		name:    "offers",
		url:     c.endpoints.Catalog + "/catalog/api/shared/namespace/" + url.PathEscape(namespace) + "/offers?" + q.Encode(),
		auth:    bearer(s),
	}
	var doc struct {
		Elements []json.RawMessage `json:"elements"`
		Paging   struct {
			Start int `json:"start"`
			Count int `json:"count"`
			Total int `json:"total"`
		} `json:"paging"`
	}
	if err := c.getJSON(ctx, r, &doc); err != nil {
		return OfferPage{}, err
	}
	offers, err := decodeRecords(r, doc.Elements, func(o *Offer, raw json.RawMessage) { o.Raw = raw })
	if err != nil {
		return OfferPage{}, err
	}
	return OfferPage{Offers: offers, Start: doc.Paging.Start, Count: doc.Paging.Count, Total: doc.Paging.Total}, nil
}

// Offers reads all the offers of a namespace, a thousand a request. Not
// everything listed is on sale to the public: some offers are hidden, for
// code redemption only, or the developer's own. A namespace can have none.
//
// When a request fails, the offers of the requests before it are returned
// with the error.
func (c *Client) Offers(ctx context.Context, s SignIn, namespace string, p OfferParams) ([]Offer, error) {
	var all []Offer
	for {
		page, err := c.OffersPage(ctx, s, namespace, p, len(all), offersPerRequest)
		if err != nil {
			return all, err
		}
		all = append(all, page.Offers...)
		if len(page.Offers) == 0 || len(all) >= page.Total {
			return all, nil
		}
	}
}
