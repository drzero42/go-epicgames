package epicgames

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

// StoreSearchParams says what the store is searched for and what of each
// offer found is asked for. The zero value finds everything in the store and
// asks for each offer's ID and Namespace alone.
//
// Each field but Count and Details narrows, orders or words the result as
// Epic does it: a value goes to Epic as it is. An empty string, a zero and a
// nil leave the choice to Epic.
type StoreSearchParams struct {
	// Keywords is what to search for. Epic finds offers that have all the
	// words, near misses of them and more than titles alone: which of the
	// offers is the one meant is for the caller to say.
	Keywords string
	// Country asks for what each offer costs now in that country, such as
	// "DK", and is the country PriceRange and an order by price go by: Epic
	// goes by the prices in USD without one. A country Epic does not know
	// fails the search.
	Country string
	// Locale is the language of the offers' texts, such as "de", and also of
	// the texts Epic searches. Without one, and for one Epic does not know,
	// they are English.
	Locale string
	// Count is how many offers a page asks for. Epic gives 40 at most, also
	// when asked for more, and 40 when not told.
	Count int
	// Details asks for every field a [StoreOffer] has. Without it an offer
	// comes with its ID, its Namespace and, with a Country, its Price, and
	// nothing else.
	Details bool

	// Namespace asks for the offers of a namespace, and ItemNamespace for
	// those that grant an item of one. Several namespaces are separated by
	// "|" in Namespace.
	Namespace     string
	ItemNamespace string
	// Category asks for the offers in a category or one below it, such as
	// "games" or "games/edition/base". Several are separated by "|", and an
	// offer in any of them is found.
	Category string
	// OfferType asks for one type of offer, such as "BASE_GAME".
	OfferType string
	// Tag asks for the offers that have a tag, by the tag's ID. Several are
	// separated by "|", and only an offer that has them all is found.
	Tag string
	// SupportedPlatform asks for the offers for a platform: "Windows",
	// "Android" and "iOS" have been seen to find some. Several are separated
	// by "|", and an offer for any of them is found.
	SupportedPlatform string
	// Status asks for the offers with a status, such as "SUNSET", which are
	// not found otherwise. Several are separated by "|".
	Status string
	// AllowCountries asks for the offers that may be sold in a country.
	// Several are separated by a comma, and only an offer that may be sold in
	// them all is found.
	AllowCountries string

	// OnSale, FreeGame and ComingSoon ask for the offers that are so, or for
	// those that are not. Nil asks for both.
	OnSale     *bool
	FreeGame   *bool
	ComingSoon *bool

	// EffectiveDate and ReleaseDate ask for the offers with that date in a
	// range, such as "[2026-01-01,2026-02-01]". Either end can be left out,
	// and an end can be a time, such as "2026-01-01T00:00:00.000Z".
	EffectiveDate string
	ReleaseDate   string
	// PriceRange asks for the offers whose price now is in a range, such as
	// "[0,1000]", in hundredths of Country's currency. Either end can be left
	// out, and "(" or ")" leaves an end's own value out.
	PriceRange string

	// SortBy is what Epic orders the offers by: "relevancy", "title",
	// "currentPrice", "discountPercentage", "releaseDate", "pcReleaseDate",
	// "effectiveDate", "creationDate", "lastModifiedDate" and "viewableDate"
	// are the ones known. Epic refuses one it does not know.
	SortBy string
	// SortDir is "ASC" or "DESC". Epic takes it for "DESC" when not told.
	SortDir string
}

// StoreSearchPage is one page of what a search of the store found.
type StoreSearchPage struct {
	Offers []StoreOffer
	// Start is the number of the page's first offer among those found,
	// counted from 0, and Count how many offers Epic gives a page: the last
	// page can hold fewer. Start is lower than the one asked for when the page
	// would have ended past the first 10,000 offers.
	Start int
	Count int
	// Total is how many offers Epic found.
	Total int
}

// storeSearch is the name of the store's search calls, by the page and
// whole.
const storeSearch = "store search"

// query writes the search for the page that begins at start, with the
// arguments the caller chose and no others.
func (p StoreSearchParams) query(start int) (query string, variables map[string]any) {
	selection := selectionSet{text: "id namespace"}
	if p.Details {
		selection.text = storeOfferSelection
	}
	var args []given
	give := func(name, kind string, value any) {
		args = append(args, given{argument{name, kind}, value})
	}
	if p.Country != "" {
		price := priceIn(p.Country)
		selection = selection.with(price)
		// The search takes the country too, from the variable the price uses.
		args = append(args, price.uses...)
	}
	for _, a := range []struct{ name, value string }{
		{"keywords", p.Keywords},
		{"locale", p.Locale},
		{"namespace", p.Namespace},
		{"itemNs", p.ItemNamespace},
		{"category", p.Category},
		{"offerType", p.OfferType},
		{"tag", p.Tag},
		{"supportedPlatform", p.SupportedPlatform},
		{"status", p.Status},
		{"allowCountries", p.AllowCountries},
		{"effectiveDate", p.EffectiveDate},
		{"releaseDate", p.ReleaseDate},
		{"priceRange", p.PriceRange},
		{"sortBy", p.SortBy},
		{"sortDir", p.SortDir},
	} {
		if a.value != "" {
			give(a.name, "String", a.value)
		}
	}
	for _, a := range []struct {
		name  string
		value *bool
	}{{"onSale", p.OnSale}, {"freeGame", p.FreeGame}, {"comingSoon", p.ComingSoon}} {
		if a.value != nil {
			give(a.name, "Boolean", *a.value)
		}
	}
	for _, a := range []struct {
		name  string
		value int
	}{{"count", p.Count}, {"start", start}} {
		if a.value != 0 {
			give(a.name, "Int", a.value)
		}
	}

	passed := ""
	if len(args) > 0 {
		pass := make([]string, len(args))
		for i, a := range args {
			pass[i] = a.pass("")
		}
		passed = "(" + strings.Join(pass, ", ") + ")"
	}
	return "query " + declarations(args) + "{ Catalog { searchStore" + passed + " { elements { " + selection.text +
		" } paging { start count total } } } }", variablesOf(args)
}

// StoreSearchPage searches the store and reads one page of the offers found,
// in Epic's order, beginning with offer number start, counted from 0. It
// needs no sign-in. A search that finds nothing gives no offers and no error.
//
// Epic gives none but the first 10,000 offers found. Asked for a page
// that would end past them, it gives the last full page of them, which can
// hold offers read before: the page's Start says where it begins.
//
// When the store sends errors beside the offers, the page is returned with an
// error that is [ErrPartial] and holds what Epic said about each failure. That
// Epic has no store page for an offer is not one: the offer comes without
// OfferMappings.
func (c *Client) StoreSearchPage(ctx context.Context, s SignIn, p StoreSearchParams, start int) (StoreSearchPage, error) {
	page, entries, err := c.readStoreSearchPage(ctx, s, p, start)
	if err != nil {
		return StoreSearchPage{}, err
	}
	return page, outcome(storeSearch, entries, len(page.Offers) > 0, nil)
}

// readStoreSearchPage reads one page as [Client.StoreSearchPage] does, and
// returns the errors Epic sent with it as they are.
func (c *Client) readStoreSearchPage(ctx context.Context, s SignIn, p StoreSearchParams, start int) (StoreSearchPage, []GraphQLError, error) {
	query, variables := p.query(start)
	var data struct {
		Catalog struct {
			SearchStore struct {
				Elements []StoreOffer `json:"elements"`
				Paging   struct {
					Start int `json:"start"`
					Count int `json:"count"`
					Total int `json:"total"`
				} `json:"paging"`
			} `json:"searchStore"`
		} `json:"Catalog"`
	}
	entries, err := c.graphql(ctx, call{name: storeSearch, signIn: s, needs: needsNothing}, query, variables, &data)
	if err != nil {
		return StoreSearchPage{}, nil, err
	}
	found := data.Catalog.SearchStore
	return StoreSearchPage{
		Offers: found.Elements,
		Start:  found.Paging.Start,
		Count:  found.Paging.Count,
		Total:  found.Paging.Total,
	}, entries, nil
}

// StoreSearch searches the store and reads the offers found, page by page, in
// Epic's order, until it has them all or has most of them. It needs no
// sign-in. A search that finds nothing gives no offers and no error.
//
// Every 40 offers cost a request, and a search with little to narrow it finds
// thousands: most is there so that the caller says how far to go. It must be
// above zero, or the call fails without asking Epic. When as many offers as
// most come back, Epic may have found more: the Total of a
// [Client.StoreSearchPage] says how many.
//
// Epic gives none but the first 10,000 offers found. When it found more and
// most asks for them, those are returned with an error that is
// [ErrSearchLimit].
//
// The store can send a page with errors beside it. The reading goes on past
// such a page, and the error is [ErrPartial] and holds what Epic said about
// each failure. As for [Client.StoreSearchPage], an offer without a store page
// is not one. When a page fails whole, the offers of the pages before it are
// returned with the error, which is not [ErrPartial].
func (c *Client) StoreSearch(ctx context.Context, s SignIn, p StoreSearchParams, most int) ([]StoreOffer, error) {
	if most <= 0 {
		return nil, fmt.Errorf("epicgames: %s: the most offers to read must be above zero, not %d", storeSearch, most)
	}
	// The cursor is only what follow tells the pages apart by.
	start := 0
	perPage := p.Count
	var failed []GraphQLError
	offers, err := follow(ServiceStore, storeSearch, func(string) ([]StoreOffer, string, error) {
		// The last page asks for no more offers than are still wanted.
		p.Count = most - start
		if perPage != 0 {
			p.Count = min(perPage, p.Count)
		}
		page, entries, err := c.readStoreSearchPage(ctx, s, p, start)
		if err != nil {
			return nil, "", err
		}
		if len(page.Offers) == 0 && len(entries) > 0 {
			// Epic gave nothing of this page, which ends the reading.
			return nil, "", outcome(storeSearch, entries, false, nil)
		}
		// Past the last page it gives, Epic gives that page again: what comes
		// before the offer asked for has been read already.
		read := max(0, start-page.Start)
		if read > 0 && read >= len(page.Offers) {
			return nil, "", fmt.Errorf("%w: the first %d of %d", ErrSearchLimit, start, page.Total)
		}
		failed = append(failed, entries...)
		start = page.Start + page.Count
		next := ""
		if start < min(page.Total, most) {
			next = strconv.Itoa(start)
		}
		return page.Offers[read:], next, nil
	})
	return offers, outcome(storeSearch, failed, len(offers) > 0, err)
}
