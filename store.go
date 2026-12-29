package epicgames

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"
)

// StoreOffer is an offer as the store's GraphQL service gives it: the same
// thing an [Offer] is, with fewer fields and with what it costs now. Which
// fields are filled depends on the call. A string Epic gives as null is
// empty here.
type StoreOffer struct {
	ID              string  `json:"id"`
	Namespace       string  `json:"namespace"`
	Title           string  `json:"title"`
	Description     string  `json:"description"`
	LongDescription string  `json:"longDescription"`
	OfferType       string  `json:"offerType"`
	Status          string  `json:"status"`
	ProductSlug     string  `json:"productSlug"`
	URLSlug         string  `json:"urlSlug"`
	URL             string  `json:"url"`
	Developer       string  `json:"developer"`
	Seller          *Seller `json:"seller"`

	EffectiveDate        *time.Time `json:"effectiveDate"`
	ExpiryDate           *time.Time `json:"expiryDate"`
	ReleaseDate          *time.Time `json:"releaseDate"`
	IsCodeRedemptionOnly bool       `json:"isCodeRedemptionOnly"`

	KeyImages        []StoreKeyImage  `json:"keyImages"`
	Items            []StoreOfferItem `json:"items"`
	Categories       []Category       `json:"categories"`
	Tags             []StoreTag       `json:"tags"`
	CustomAttributes []StoreAttribute `json:"customAttributes"`

	// OfferMappings are the store pages that show the offer. A base game or a
	// bundle has been seen to have one, of type "productHome", and an edition,
	// a DLC or an add-on one of type "offer". Nil and empty both mean that the
	// offer has no page: Epic answers either way. It is also nil when the call
	// did not ask for it, and when Epic failed to give it, which the call's
	// error then says. ProductSlug and URLSlug are not the page's address,
	// though either can be the same as its slug.
	OfferMappings []StoreOfferMapping `json:"offerMappings"`

	// Price is what the offer costs in the country asked for. It is nil
	// when no price was asked for, and when Epic gives no price for it: a
	// country it does not know gets none, and no error, but a search with such
	// a country fails.
	Price *StorePrice `json:"price,omitempty"`
}

// StoreKeyImage is one picture of a [StoreOffer].
type StoreKeyImage struct {
	Type string `json:"type"`
	URL  string `json:"url"`
}

// StoreOfferItem names a catalog item a [StoreOffer] grants.
type StoreOfferItem struct {
	ID        string `json:"id"`
	Namespace string `json:"namespace"`
}

// StoreTag is one of the store's tags on a [StoreOffer].
type StoreTag struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// StoreOfferMapping is one of the store's pages that show a [StoreOffer].
type StoreOfferMapping struct {
	PageSlug string `json:"pageSlug"`
	PageType string `json:"pageType"`
}

// StoreAttribute is one free-form detail, as the store gives them: a list
// of keys and values, where the catalog service gives an object.
type StoreAttribute struct {
	Key   string `json:"key"`
	Value string `json:"value"`
	// Type is given for a catalog item's attributes, not an offer's.
	Type string `json:"type,omitempty"`
}

// StorePrice is what a [StoreOffer] costs in one country.
type StorePrice struct {
	TotalPrice TotalPrice `json:"totalPrice"`
}

// TotalPrice holds an offer's prices as whole numbers of the currency's
// smallest unit: 5900 for 59.00.
type TotalPrice struct {
	// OriginalPrice is the regular price in the country's currency.
	OriginalPrice int64 `json:"originalPrice"`
	// DiscountPrice is what the offer costs now. It equals OriginalPrice
	// when the offer is not on sale.
	DiscountPrice int64 `json:"discountPrice"`
	// Discount is the difference between the two.
	Discount     int64  `json:"discount"`
	CurrencyCode string `json:"currencyCode"`
}

// OfferRef names an offer: its namespace and its id, as the offers list
// gives them.
type OfferRef struct {
	Namespace string
	ID        string
}

const storeOfferSelection = "id namespace title description longDescription offerType status " +
	"productSlug urlSlug url developer seller { id name } " +
	"effectiveDate expiryDate releaseDate isCodeRedemptionOnly " +
	"keyImages { type url } items { id namespace } categories { path } tags { id name } " +
	"customAttributes { key value } offerMappings { pageSlug pageType }"

// priceIn selects what an offer costs in country, whatever country holds.
func priceIn(country string) selectionSet {
	c := given{argument{"country", "String!"}, country}
	return selectionSet{
		text: "price(" + c.pass("") + ") { totalPrice { originalPrice discountPrice discount currencyCode } }",
		uses: []given{c},
	}
}

// StorePrices reads what offers cost now in one country, such as "DK" or
// "US": this is where a sale shows. Each offer comes with its ID, its
// Namespace and its Price, and nothing else. It needs no sign-in.
//
// The country is sent as given, an empty one too. What Epic answers for an
// empty country here has not been seen.
//
// The answer has a key for every offer Epic answered for. The value is nil
// where Epic says it has no such offer. Some fifty offers go in a request.
//
// When Epic fails for some of the offers, those have no key, the rest are
// returned, and the error is [ErrPartial] and holds what Epic said about
// each failure. When a request fails whole, the offers of the requests before
// it are returned with the error, which is not [ErrPartial].
func (c *Client) StorePrices(ctx context.Context, s SignIn, country string, offers []OfferRef) (map[OfferRef]*StoreOffer, error) {
	return c.storeOffers(ctx, s, "store prices", offers, selectionSet{text: "id namespace"}.with(priceIn(country)))
}

// StoreOffers reads offers from the store with the fields a [StoreOffer]
// has, and with the price in the country given, or without a price when
// country is empty. It needs no sign-in.
//
// The answer is as [Client.StorePrices] gives it, [ErrPartial] included. That
// Epic has no store page for an offer is not a failure: the offer comes without
// OfferMappings.
func (c *Client) StoreOffers(ctx context.Context, s SignIn, country string, offers []OfferRef) (map[OfferRef]*StoreOffer, error) {
	selection := selectionSet{text: storeOfferSelection}
	if country != "" {
		selection = selection.with(priceIn(country))
	}
	return c.storeOffers(ctx, s, "store offers", offers, selection)
}

// storeOffers asks for offers with the fields in selection.
func (c *Client) storeOffers(ctx context.Context, s SignIn, name string, refs []OfferRef, selection selectionSet) (map[OfferRef]*StoreOffer, error) {
	q := aliased{
		top: "Catalog", field: "catalogOffer",
		each:      []argument{{"namespace", "String!"}, {"id", "String!"}},
		selection: selection,
		missing:   true,
	}
	offers := make(map[OfferRef]*StoreOffer, len(refs))
	err := askEach(ctx, c, call{name: name, signIn: s, needs: needsNothing}, q, len(refs),
		func(thing int) []any { return []any{refs[thing].Namespace, refs[thing].ID} },
		func(thing int, offer *StoreOffer) { offers[refs[thing]] = offer })
	return offers, err
}

// WishlistItem is one offer the player has put on the wishlist.
type WishlistItem struct {
	// ID is the wishlist entry's own id; OfferID and Namespace name the
	// offer.
	ID        string    `json:"id"`
	OfferID   string    `json:"offerId"`
	Namespace string    `json:"namespace"`
	Created   time.Time `json:"created"`
	Updated   time.Time `json:"updated"`
	// Order and IsFirstTime have only been seen null, so they are kept as
	// Epic sends them.
	Order       json.RawMessage `json:"order"`
	IsFirstTime json.RawMessage `json:"isFirstTime"`
	// Offer is nil unless asked for, and when Epic failed to give it.
	Offer *StoreOffer `json:"offer,omitempty"`
}

// WishlistParams says what the wishlist is asked for. The zero value asks
// for the entries alone.
type WishlistParams struct {
	// Offers asks for each entry's offer, with the fields a [StoreOffer]
	// has.
	Offers bool
	// Country asks for what each entry's offer costs now in that country.
	// Without Offers, the offer comes with its ID, its Namespace and its
	// Price, and nothing else.
	Country string
}

// Wishlist reads the signed-in player's wishlist. An account with nothing
// on its wishlist gets an empty list.
//
// When the store sends errors beside the entries, every entry that came is
// returned with an error that is [ErrPartial] and holds what Epic said about
// each failure. Epic has not been seen to fail for one entry's offer; going
// by how it answers for a library record's catalog item, that entry comes
// without its Offer. That counts as a failure whatever its status, a 404
// too: unlike in [Client.StorePrices], how Epic answers here for an offer it
// no longer has is not known.
//
// A 404 for an offer's store pages alone is no failure: the offer comes without
// OfferMappings. How Epic answers here for an offer without a page has not
// been seen either, and this goes by how it answers in [Client.StoreOffers]
// and a search.
func (c *Client) Wishlist(ctx context.Context, s SignIn, p WishlistParams) ([]WishlistItem, error) {
	const name = "wishlist"
	var offer selectionSet
	if p.Offers {
		offer.text = storeOfferSelection
	} else if p.Country != "" {
		offer.text = "id namespace"
	}
	if p.Country != "" {
		offer = offer.with(priceIn(p.Country))
	}
	if offer.text != "" {
		offer.text = " offer { " + offer.text + " }"
	}
	query := "query " + declarations(offer.uses) + "{ Wishlist { wishlistItems { elements { " +
		"id offerId namespace created updated order isFirstTime" + offer.text + " } } } }"
	var data struct {
		Wishlist struct {
			WishlistItems struct {
				Elements []WishlistItem `json:"elements"`
			} `json:"wishlistItems"`
		} `json:"Wishlist"`
	}
	entries, err := c.graphql(ctx, call{name: name, signIn: s, needs: needsSignIn}, query, variablesOf(offer.uses), &data)
	if err != nil {
		return nil, err
	}
	items := data.Wishlist.WishlistItems.Elements
	return items, outcome(name, entries, len(items) > 0, nil)
}

// StoreLibraryRecord is one record of the account's library as the store's
// GraphQL service gives it: the library service's record, without Country
// and Platform, and with the thing's catalog item and the game's
// achievement totals when they were asked for.
type StoreLibraryRecord struct {
	Namespace       string    `json:"namespace"`
	CatalogItemID   string    `json:"catalogItemId"`
	AppName         string    `json:"appName"`
	ProductID       string    `json:"productId"`
	SandboxName     string    `json:"sandboxName"`
	SandboxType     string    `json:"sandboxType"`
	RecordType      string    `json:"recordType"`
	AcquisitionDate time.Time `json:"acquisitionDate"`
	// AvailableDate is null on most records, and then the zero time.
	AvailableDate StoreTime           `json:"availableDate"`
	Dependencies  []LibraryDependency `json:"dependencies"`

	// CatalogItem is nil unless asked for.
	CatalogItem *StoreCatalogItem `json:"catalogItem,omitempty"`
	// Achievements is the game's totals, without the achievements
	// themselves. It is nil unless asked for, and for a game without
	// achievements.
	Achievements *GameAchievements `json:"achievements,omitempty"`
}

// StoreCatalogItem is a catalog item as the store's GraphQL service gives
// it with a library record. A string Epic gives as null is empty here.
type StoreCatalogItem struct {
	ID               string    `json:"id"`
	Namespace        string    `json:"namespace"`
	Title            string    `json:"title"`
	Description      string    `json:"description"`
	LongDescription  string    `json:"longDescription"`
	Developer        string    `json:"developer"`
	ItemType         string    `json:"itemType"`
	Status           string    `json:"status"`
	EntitlementName  string    `json:"entitlementName"`
	EntitlementType  string    `json:"entitlementType"`
	CreationDate     StoreTime `json:"creationDate"`
	LastModifiedDate StoreTime `json:"lastModifiedDate"`
	EULAIDs          []string  `json:"eulaIds"`
	TechnicalDetails string    `json:"technicalDetails"`

	Categories       []Category         `json:"categories"`
	KeyImages        []StoreItemImage   `json:"keyImages"`
	ReleaseInfo      []StoreReleaseInfo `json:"releaseInfo"`
	CustomAttributes []StoreAttribute   `json:"customAttributes"`

	// MainGameItem is the game a DLC belongs to, and DLCItemList a game's
	// other items. Both come with the ID only.
	MainGameItem *StoreItemRef  `json:"mainGameItem"`
	DLCItemList  []StoreItemRef `json:"dlcItemList"`
	// Offers is almost always empty: it does not lead from a thing to what
	// the store sells it as.
	Offers []StoreOfferItem `json:"offers"`
}

// StoreReleaseInfo is one release of a [StoreCatalogItem].
type StoreReleaseInfo struct {
	AppID    string   `json:"appId"`
	Platform []string `json:"platform"`
	// DateAdded is null on some releases, and then the zero time.
	DateAdded StoreTime `json:"dateAdded"`
}

// StoreItemImage is one picture of a [StoreCatalogItem].
type StoreItemImage struct {
	Type         string    `json:"type"`
	URL          string    `json:"url"`
	Alt          string    `json:"alt"`
	Width        int       `json:"width"`
	Height       int       `json:"height"`
	Size         int64     `json:"size"`
	MD5          string    `json:"md5"`
	UploadedDate StoreTime `json:"uploadedDate"`
}

// StoreTime is a time as the store gives it with a catalog item: where the
// other services write a time out, the store sends a string holding the
// milliseconds since 1970. Both are read. A null is the zero time.
type StoreTime struct {
	time.Time
}

// UnmarshalJSON reads a time in either form.
func (t *StoreTime) UnmarshalJSON(b []byte) error {
	if string(b) == "null" {
		t.Time = time.Time{}
		return nil
	}
	text := string(b)
	if len(b) > 0 && b[0] == '"' {
		if err := json.Unmarshal(b, &text); err != nil {
			return err
		}
	}
	if ms, err := strconv.ParseInt(text, 10, 64); err == nil {
		t.Time = time.UnixMilli(ms).UTC()
		return nil
	}
	parsed, err := time.Parse(time.RFC3339, text)
	if err != nil {
		return err
	}
	t.Time = parsed
	return nil
}

// StoreItemRef names a catalog item by its id.
type StoreItemRef struct {
	ID string `json:"id"`
}

// StoreLibraryParams says what the store's library list is asked for. The
// zero value asks for every record, bare.
type StoreLibraryParams struct {
	// IncludeNamespaces asks for these namespaces' records only.
	IncludeNamespaces []string
	// CatalogItem asks for each record's catalog item.
	CatalogItem bool
	// Achievements asks for each record's achievement totals.
	Achievements bool
}

// StoreLibraryPage is one page of the store's library list.
type StoreLibraryPage struct {
	Records []StoreLibraryRecord
	// NextCursor asks for the page after this one. It is empty on the last.
	NextCursor string
	StateToken string
}

const storeCatalogItemSelection = "id namespace title description longDescription developer itemType status " +
	"entitlementName entitlementType creationDate lastModifiedDate eulaIds technicalDetails " +
	"categories { path } keyImages { type url alt width height size md5 uploadedDate } " +
	"releaseInfo { appId platform dateAdded } customAttributes { key value type } " +
	"mainGameItem { id } dlcItemList { id } offers { id namespace }"

// storeLibrary is the name of the store's library calls, by the page and
// whole.
const storeLibrary = "store library"

// StoreLibraryPage reads one page of the account's library from the store:
// the first when cursor is empty, otherwise the one the cursor of the page
// before leads to.
//
// The store can answer with a page and errors both, when it failed to get
// some records' catalog items: the page is then returned with an error that
// is [ErrPartial], and those records have no CatalogItem.
func (c *Client) StoreLibraryPage(ctx context.Context, s SignIn, p StoreLibraryParams, cursor string) (StoreLibraryPage, error) {
	page, entries, err := c.readStoreLibraryPage(ctx, s, p, cursor)
	if err != nil {
		return StoreLibraryPage{}, err
	}
	return page, outcome(storeLibrary, entries, len(page.Records) > 0, nil)
}

// readStoreLibraryPage reads one page as [Client.StoreLibraryPage] does, and
// returns the errors Epic sent with it as they are.
func (c *Client) readStoreLibraryPage(ctx context.Context, s SignIn, p StoreLibraryParams, cursor string) (StoreLibraryPage, []GraphQLError, error) {
	selection := "namespace catalogItemId appName productId sandboxName sandboxType recordType " +
		"acquisitionDate availableDate dependencies { namespace catalogItemId }"
	if p.CatalogItem {
		selection += " catalogItem { " + storeCatalogItemSelection + " }"
	}
	if p.Achievements {
		selection += " achievements { " + gameTotalsSelection + " }"
	}
	args := "cursor: $cursor"
	if len(p.IncludeNamespaces) > 0 {
		// The type of params has no name the service tells, so the
		// namespaces go into the query as JSON strings, which are GraphQL
		// strings too.
		list, err := json.Marshal(p.IncludeNamespaces)
		if err != nil {
			return StoreLibraryPage{}, nil, fmt.Errorf("epicgames: %s: %w", storeLibrary, err)
		}
		args += ", params: { includeNs: " + string(list) + " }"
	}
	query := "query ($cursor: String) { Library { libraryItems(" + args + ") { records { " + selection +
		" } responseMetadata { nextCursor stateToken } } } }"
	variables := map[string]any{}
	if cursor != "" {
		variables["cursor"] = cursor
	}

	var data struct {
		Library struct {
			LibraryItems struct {
				Records []struct {
					StoreLibraryRecord
					Achievements *wireGameAchievements `json:"achievements"`
				} `json:"records"`
				ResponseMetadata struct {
					NextCursor string `json:"nextCursor"`
					StateToken string `json:"stateToken"`
				} `json:"responseMetadata"`
			} `json:"libraryItems"`
		} `json:"Library"`
	}
	entries, err := c.graphql(ctx, call{name: storeLibrary, signIn: s, needs: needsSignIn}, query, variables, &data)
	if err != nil {
		return StoreLibraryPage{}, nil, err
	}
	items := data.Library.LibraryItems
	page := StoreLibraryPage{
		Records:    make([]StoreLibraryRecord, len(items.Records)),
		NextCursor: items.ResponseMetadata.NextCursor,
		StateToken: items.ResponseMetadata.StateToken,
	}
	for i, rec := range items.Records {
		page.Records[i] = rec.StoreLibraryRecord
		page.Records[i].Achievements = rec.Achievements.game()
	}
	return page, entries, nil
}

// StoreLibrary reads the account's whole library from the store, page by
// page. With the catalog item and the achievement totals asked for, one
// pass gives each thing's title, kind and platforms and whether it has
// achievements, in a handful of requests where [Client.CatalogItems] needs
// one per namespace.
//
// The store can send a page with errors beside it, when it failed to get
// some records' catalog items. The reading goes on past such a page: every
// record is returned, those ones without a CatalogItem, and the error is
// [ErrPartial] and holds what Epic said about each failure. When a page fails
// whole, the records of the pages before it are returned with the error,
// which is not [ErrPartial].
func (c *Client) StoreLibrary(ctx context.Context, s SignIn, p StoreLibraryParams) ([]StoreLibraryRecord, error) {
	var failed []GraphQLError
	records, err := follow(ServiceStore, storeLibrary, func(cursor string) ([]StoreLibraryRecord, string, error) {
		page, entries, err := c.readStoreLibraryPage(ctx, s, p, cursor)
		if err != nil {
			return nil, "", err
		}
		if len(page.Records) == 0 && len(entries) > 0 {
			// Epic gave nothing of this page, which ends the reading.
			return nil, "", outcome(storeLibrary, entries, false, nil)
		}
		failed = append(failed, entries...)
		return page.Records, page.NextCursor, nil
	})
	return records, outcome(storeLibrary, failed, len(records) > 0, err)
}
