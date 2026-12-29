package epicgames

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// finds answers a search as the store does for keywords it finds total
// offers for, named offer-0 and on: at most 40 offers a page, and never one
// past the first 10,000. A start beyond those gets the last page there is.
func finds(total int, v map[string]any) string {
	number := func(name string, fallback int) int {
		if n, ok := v[name].(float64); ok && n != 0 {
			return int(n)
		}
		return fallback
	}
	count := min(number("count", 40), 40)
	start := min(number("start", 0), 10_000-count)
	var offers []string
	for i := start; i < min(start+count, total); i++ {
		offers = append(offers, fmt.Sprintf(`{"id":"offer-%d","namespace":"ns"}`, i))
	}
	return searchAnswer(start, count, total, offers...)
}

// searchAnswer is the store's answer to a search, without the brace that
// ends it, so that a test can put errors beside the data.
func searchAnswer(start, count, total int, offers ...string) string {
	return fmt.Sprintf(`{"data":{"Catalog":{"searchStore":{"elements":[%s],"paging":{"start":%d,"count":%d,"total":%d}}}}`,
		strings.Join(offers, ","), start, count, total)
}

func offerIDs(offers []StoreOffer) []string {
	ids := make([]string, len(offers))
	for i, o := range offers {
		ids[i] = o.ID
	}
	return ids
}

func TestStoreSearchPageGivesWhatEpicFoundInItsOrder(t *testing.T) {
	c, f := store(t, func(query string, v map[string]any) (int, string) {
		if v["keywords"] != "hades" || v["country"] != "DK" || v["count"] != 3.0 || v["start"] != 3.0 {
			t.Errorf("the search was asked with %v", v)
		}
		return http.StatusOK, searchAnswer(3, 3, 8,
			`{"id":"b","namespace":"ns2","title":"Hades II","url":null,"offerType":"BASE_GAME","keyImages":[{"type":"Thumbnail","url":"https://example.com/b"}],
				"price":{"totalPrice":{"originalPrice":18900,"discountPrice":13230,"discount":5670,"currencyCode":"DKK"}}}`,
			`{"id":"a","namespace":"ns1","title":"Something else","price":null}`,
			`{"id":"b","namespace":"ns2","title":"Hades II","price":null}`) + "}"
	})
	page, err := c.StoreSearchPage(context.Background(), SignIn{}, StoreSearchParams{Keywords: "hades", Country: "DK", Count: 3, Details: true}, 3)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := offerIDs(page.Offers), []string{"b", "a", "b"}; !slices.Equal(got, want) {
		t.Errorf("got the offers %v, want %v as Epic gave them", got, want)
	}
	if page.Start != 3 || page.Count != 3 || page.Total != 8 {
		t.Errorf("paging is start %d, count %d, total %d, want 3, 3 and 8", page.Start, page.Count, page.Total)
	}
	first := page.Offers[0]
	if first.Title != "Hades II" || len(first.KeyImages) != 1 || first.Price == nil || first.Price.TotalPrice.DiscountPrice != 13230 {
		t.Errorf("the first offer is %+v", first)
	}
	if page.Offers[1].Price != nil {
		t.Errorf("an offer without a price got %+v", page.Offers[1].Price)
	}
	if _, sent := f.seen()[0].Header["Authorization"]; sent {
		t.Errorf("an Authorization header was sent without a sign-in")
	}
}

func TestStoreSearchAsksForOnlyWhatTheCallerChose(t *testing.T) {
	yes, no := true, false
	tests := map[string]struct {
		params    StoreSearchParams
		variables map[string]any
		asks      []string
		without   []string
	}{
		"nothing chosen": {
			variables: map[string]any{},
			asks:      []string{"searchStore {", "id namespace"},
			without:   []string{"title", "price"},
		},
		"ids and prices": {
			params:    StoreSearchParams{Keywords: "hades", Country: "DK"},
			variables: map[string]any{"keywords": "hades", "country": "DK"},
			asks:      []string{"keywords: $keywords", "country: $country", "id namespace", "totalPrice"},
			without:   []string{"title", "description", "keyImages"},
		},
		"details without a price": {
			params:    StoreSearchParams{Keywords: "hades", Details: true},
			variables: map[string]any{"keywords": "hades"},
			asks:      []string{"title", "longDescription", "keyImages"},
			without:   []string{"price", "country"},
		},
		"everything": {
			params: StoreSearchParams{
				Keywords: "k", Country: "DK", Locale: "de", Count: 7,
				Namespace: "ns", ItemNamespace: "ins", Category: "games", OfferType: "DLC", Tag: "1216",
				SupportedPlatform: "Windows", Status: "SUNSET", AllowCountries: "DK,US",
				OnSale: &no, FreeGame: &yes, ComingSoon: &no,
				EffectiveDate: "[2026-01-01,]", ReleaseDate: "[,2026-02-01]", PriceRange: "[0,1000]",
				SortBy: "title", SortDir: "ASC",
			},
			variables: map[string]any{
				"keywords": "k", "country": "DK", "locale": "de", "count": 7.0,
				"namespace": "ns", "itemNs": "ins", "category": "games", "offerType": "DLC", "tag": "1216",
				"supportedPlatform": "Windows", "status": "SUNSET", "allowCountries": "DK,US",
				"onSale": false, "freeGame": true, "comingSoon": false,
				"effectiveDate": "[2026-01-01,]", "releaseDate": "[,2026-02-01]", "priceRange": "[0,1000]",
				"sortBy": "title", "sortDir": "ASC",
			},
			asks: []string{"$count: Int", "$onSale: Boolean", "$country: String!", "itemNs: $itemNs"},
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			c, _ := store(t, func(query string, v map[string]any) (int, string) {
				if fmt.Sprint(v) != fmt.Sprint(tt.variables) {
					t.Errorf("the variables are %v, want %v", v, tt.variables)
				}
				for name := range v {
					if !strings.Contains(query, "$"+name+": ") || !strings.Contains(query, ": $"+name) {
						t.Errorf("the query does not declare and use $%s: %s", name, query)
					}
				}
				for _, s := range tt.asks {
					if !strings.Contains(query, s) {
						t.Errorf("the query does not have %q: %s", s, query)
					}
				}
				for _, s := range tt.without {
					if strings.Contains(query, s) {
						t.Errorf("the query asks for %q, which nobody chose: %s", s, query)
					}
				}
				return http.StatusOK, finds(1, v) + "}"
			})
			if _, err := c.StoreSearchPage(context.Background(), SignIn{}, tt.params, 0); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// searchFailed is how the store answers a search it could not make.
const searchFailed = `{"data":{"Catalog":{"searchStore":null}},"errors":[{"message":"CatalogQuery/searchStore: timeout of 2000ms exceeded",
	"path":["Catalog","searchStore"],"status":200}]}`

// offerPartFailed ends an answer in which part of the first offer failed. It
// has the shape the store was seen to give for offerMappings, here for
// another field: a 404 for offerMappings is no failure.
const offerPartFailed = `,"errors":[{"message":"CatalogOffer/tags: Request failed with status code 404",
	"path":["Catalog","searchStore","elements",0,"tags"],"status":404}]}`

func TestAStoreSearchPageWithErrorsIsAPartialAnswer(t *testing.T) {
	body := searchAnswer(0, 40, 1, `{"id":"a","namespace":"ns","title":"A","tags":null}`) +
		offerPartFailed
	c, _ := store(t, func(string, map[string]any) (int, string) { return http.StatusOK, body })
	page, err := c.StoreSearchPage(context.Background(), SignIn{}, StoreSearchParams{Details: true}, 0)
	checkKind(t, err, ErrPartial)
	if len(page.Offers) != 1 || page.Total != 1 {
		t.Errorf("got %+v, want the offer that came", page)
	}

	body = searchFailed
	page, err = c.StoreSearchPage(context.Background(), SignIn{}, StoreSearchParams{Details: true}, 0)
	checkKind(t, err, "")
	var e *Error
	if !errors.As(err, &e) || len(e.GraphQL) != 1 {
		t.Errorf("err = %v, want what Epic said", err)
	}
	if len(page.Offers) != 0 {
		t.Errorf("got %+v from a search that failed", page)
	}
}

func TestStoreSearchFollowsThePagesToTheEnd(t *testing.T) {
	tests := map[string]struct {
		found, count int
		starts       []any
	}{
		"nothing found":             {found: 0, starts: []any{nil}},
		"one page":                  {found: 6, starts: []any{nil}},
		"several pages":             {found: 95, starts: []any{nil, 40.0, 80.0}},
		"a last page that is full":  {found: 6, count: 3, starts: []any{nil, 3.0}},
		"more a page than Epic has": {found: 95, count: 100, starts: []any{nil, 40.0, 80.0}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			c, f := store(t, func(_ string, v map[string]any) (int, string) { return http.StatusOK, finds(tt.found, v) + "}" })
			offers, err := c.StoreSearch(context.Background(), SignIn{}, StoreSearchParams{Keywords: "k", Count: tt.count}, 20_000)
			if err != nil {
				t.Fatal(err)
			}
			if got, want := offerIDs(offers), names("offer", tt.found); !slices.Equal(got, want) {
				t.Errorf("got the offers %v, want all %d in Epic's order", got, tt.found)
			}
			var starts []any
			for _, r := range f.seen() {
				_, v := r.graphql(t)
				starts = append(starts, v["start"])
			}
			if !slices.Equal(starts, tt.starts) {
				t.Errorf("asked for the pages at %v, want %v", starts, tt.starts)
			}
		})
	}
}

func TestStoreSearchGoesOnPastAPageThatCameWithErrors(t *testing.T) {
	c, _ := store(t, func(_ string, v map[string]any) (int, string) {
		if v["start"] == 40.0 {
			return http.StatusOK, finds(95, v) + offerPartFailed
		}
		return http.StatusOK, finds(95, v) + "}"
	})
	offers, err := c.StoreSearch(context.Background(), SignIn{}, StoreSearchParams{Details: true}, 20_000)
	checkKind(t, err, ErrPartial)
	if len(offers) != 95 {
		t.Errorf("got %d offers, want all 95", len(offers))
	}
}

func TestAStoreSearchCutShortKeepsThePagesBefore(t *testing.T) {
	c, f := store(t, func(_ string, v map[string]any) (int, string) {
		if v["start"] == 40.0 {
			return http.StatusOK, searchFailed
		}
		return http.StatusOK, finds(95, v) + "}"
	})
	offers, err := c.StoreSearch(context.Background(), SignIn{}, StoreSearchParams{}, 20_000)
	checkKind(t, err, "")
	if len(offers) != 40 {
		t.Errorf("got %d offers, want the 40 of the page before the failure", len(offers))
	}
	if n := len(f.seen()); n != 2 {
		t.Errorf("%d requests were made, want none after the failure", n)
	}
}

func TestStoreSearchSaysWhenEpicGivesNoMoreOfWhatItFound(t *testing.T) {
	// With 40 a page the last page Epic gives ends where one would; with 39
	// it begins in the middle of the page before.
	for _, count := range []int{40, 39} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			c, _ := store(t, func(_ string, v map[string]any) (int, string) { return http.StatusOK, finds(10_050, v) + "}" })
			offers, err := c.StoreSearch(context.Background(), SignIn{}, StoreSearchParams{Count: count}, 20_000)
			checkKind(t, err, ErrSearchLimit)
			if !slices.Equal(offerIDs(offers), names("offer", 10_000)) {
				t.Errorf("got %d offers, want the 10000 Epic gives, each once", len(offers))
			}
		})
	}
	c, _ := store(t, func(_ string, v map[string]any) (int, string) { return http.StatusOK, finds(10_000, v) + "}" })
	if offers, err := c.StoreSearch(context.Background(), SignIn{}, StoreSearchParams{}, 20_000); err != nil || len(offers) != 10_000 {
		t.Errorf("got %d offers and %v, want 10000 and no error", len(offers), err)
	}
}

func TestStoreSearchReadsNoMoreOffersThanTheCallerAllows(t *testing.T) {
	tests := map[string]struct {
		count, most int
		counts      []any
	}{
		"less than a page":          {most: 3, counts: []any{3.0}},
		"part of a later page":      {most: 50, counts: []any{50.0, 10.0}},
		"whole pages":               {count: 5, most: 10, counts: []any{5.0, 5.0}},
		"pages of the caller's own": {count: 5, most: 7, counts: []any{5.0, 2.0}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			c, f := store(t, func(_ string, v map[string]any) (int, string) { return http.StatusOK, finds(95, v) + "}" })
			offers, err := c.StoreSearch(context.Background(), SignIn{}, StoreSearchParams{Count: tt.count}, tt.most)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(offerIDs(offers), names("offer", tt.most)) {
				t.Errorf("got the offers %v, want the first %d", offerIDs(offers), tt.most)
			}
			var counts []any
			for _, r := range f.seen() {
				_, v := r.graphql(t)
				counts = append(counts, v["count"])
			}
			if !slices.Equal(counts, tt.counts) {
				t.Errorf("the pages asked for %v offers, want %v", counts, tt.counts)
			}
		})
	}
}

func TestStoreSearchWithoutAMaximumAsksEpicNothing(t *testing.T) {
	c, f := store(t, func(_ string, v map[string]any) (int, string) { return http.StatusOK, finds(95, v) + "}" })
	for _, most := range []int{0, -1} {
		if offers, err := c.StoreSearch(context.Background(), SignIn{}, StoreSearchParams{Keywords: "k"}, most); err == nil || len(offers) != 0 {
			t.Errorf("a maximum of %d gave %d offers and %v, want an error", most, len(offers), err)
		}
	}
	if n := len(f.seen()); n != 0 {
		t.Errorf("%d requests were made", n)
	}
}
