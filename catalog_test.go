package epicgames

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const (
	gameItem = `{"id":"game","namespace":"ns","title":"The Game","description":"A game","developer":"Dev","developerId":"d1",
		"itemType":"DURABLE","status":"ACTIVE","entitlementName":"game","entitlementType":"EXECUTABLE","applicationId":"app",
		"creationDate":"2026-01-02T15:04:05.678Z","lastModifiedDate":"2026-01-03T15:04:05.678Z",
		"categories":[{"path":"games"},{"path":"applications"}],
		"keyImages":[{"type":"DieselGameBox","url":"https://example.com/a.png","alt":"box","width":2560,"height":1440,"size":123456,
			"md5":"abc","uploadedDate":"2026-01-02T15:04:05.678Z"}],
		"releaseInfo":[{"id":"r1","appId":"app1","platform":["Windows","Mac"],"dateAdded":"2026-01-02T15:04:05.678Z","compatibleApps":[]}],
		"customAttributes":{"CanRunOffline":{"type":"STRING","value":"true"},"FolderName":{"type":"STRING","value":"TheGame"}},
		"ageGatings":{"PEGI":{"ageControl":12,"descriptor":"Violence","descriptorIds":[1,2],"element":"","elementIds":[],
			"gameRating":"PEGI_12","isIARC":false,"isTrad":true,"ratingImage":"https://example.com/pegi.png","ratingSystem":"PEGI",
			"ratingSystemDescription":"","rectangularRatingImage":"","title":"12"}},
		"endOfSupport":false,"unsearchable":false,"requiresSecureAccount":true,"eulaIds":["eula1"],"mainGameItemList":[],
		"aFieldFromTheFuture":{"x":1}}`
	dlcItem = `{"id":"dlc","namespace":"ns","title":"The DLC","description":"More","developer":"Dev","developerId":"d1",
		"itemType":"DURABLE","status":"ACTIVE","entitlementName":"dlc","entitlementType":"ENTITLEMENT",
		"creationDate":"2026-01-02T15:04:05.678Z","lastModifiedDate":"2026-01-03T15:04:05.678Z",
		"categories":[{"path":"addons"}],"keyImages":[],"releaseInfo":[],"customAttributes":{},"ageGatings":{},
		"endOfSupport":false,"unsearchable":false,
		"mainGameItem":{"id":"game","namespace":"ns","title":"The Game","categories":[{"path":"games"}]},
		"mainGameItemList":[{"id":"game","namespace":"ns","title":"The Game"}]}`
)

func TestCatalogItems(t *testing.T) {
	c, f := newFake(t, func(w http.ResponseWriter, r request) {
		answer(w, http.StatusOK, `{"game":`+gameItem+`,"dlc":`+dlcItem+`}`)
	})
	items, err := c.CatalogItems(context.Background(), testSignIn(), "ns", []string{"game", "dlc", "unknown"},
		CatalogParams{Country: "DK", Locale: "da", MainGameDetails: true})
	if err != nil {
		t.Fatal(err)
	}

	r := f.seen()[0]
	if r.Path != "/catalog/api/shared/namespace/ns/bulk/items" {
		t.Errorf("asked for %s", r.Path)
	}
	if got := r.Query["id"]; len(got) != 3 || got[0] != "game" || got[2] != "unknown" {
		t.Errorf("ids sent: %v", got)
	}
	if r.Query.Get("country") != "DK" || r.Query.Get("locale") != "da" || r.Query.Get("includeMainGameDetails") != "true" {
		t.Errorf("params sent: %s", r.Query.Encode())
	}
	if r.Query.Has("includeDLCDetails") {
		t.Errorf("DLC details were asked for though the caller did not")
	}

	if _, ok := items["unknown"]; ok || len(items) != 2 {
		t.Errorf("got %d items; an id Epic left out must be missing", len(items))
	}
	game := items["game"]
	if game.Title != "The Game" || game.Developer != "Dev" || game.EntitlementType != "EXECUTABLE" || game.MainGameItem != nil {
		t.Errorf("the game decoded wrongly: %+v", game)
	}
	if len(game.Categories) != 2 || game.Categories[0].Path != "games" {
		t.Errorf("categories: %+v", game.Categories)
	}
	if len(game.KeyImages) != 1 || game.KeyImages[0].Width != 2560 || game.KeyImages[0].Size != 123456 || game.KeyImages[0].UploadedDate.Year() != 2026 {
		t.Errorf("key images: %+v", game.KeyImages)
	}
	if len(game.ReleaseInfo) != 1 || game.ReleaseInfo[0].AppID != "app1" || len(game.ReleaseInfo[0].Platform) != 2 || game.ReleaseInfo[0].DateAdded == nil {
		t.Errorf("release info: %+v", game.ReleaseInfo)
	}
	if game.CustomAttributes["FolderName"].Value != "TheGame" || game.CustomAttributes["CanRunOffline"].Type != "STRING" {
		t.Errorf("custom attributes: %+v", game.CustomAttributes)
	}
	if pegi := game.AgeGatings["PEGI"]; pegi.AgeControl != 12 || len(pegi.DescriptorIDs) != 2 || !pegi.IsTrad {
		t.Errorf("age gatings: %+v", game.AgeGatings)
	}
	if game.RequiresSecureAccount == nil || !*game.RequiresSecureAccount || game.SelfRefundable != nil {
		t.Errorf("the fields some items have decoded wrongly")
	}
	if !strings.Contains(string(game.Raw), "aFieldFromTheFuture") {
		t.Errorf("Raw does not hold a field the client has no name for")
	}
	dlc := items["dlc"]
	if dlc.MainGameItem == nil || dlc.MainGameItem.ID != "game" || len(dlc.MainGameItemList) != 1 {
		t.Errorf("a DLC is told by its main game item: %+v", dlc.MainGameItem)
	}
}

func TestCatalogItemsAsksForOnlyWhatTheCallerChose(t *testing.T) {
	c, f := newFake(t, func(w http.ResponseWriter, r request) {
		answer(w, http.StatusOK, `{}`)
	})
	items, err := c.CatalogItems(context.Background(), testSignIn(), "ns", []string{"a"}, CatalogParams{})
	if err != nil || len(items) != 0 {
		t.Fatalf("items = %v, err = %v", items, err)
	}
	if raw := f.seen()[0].RawQuery; raw != "id=a" {
		t.Errorf("the address ends in ?%s, want ?id=a", raw)
	}
	q := f.seen()[0].Query
	for _, key := range []string{"country", "locale", "includeDLCDetails", "includeMainGameDetails"} {
		if q.Has(key) {
			t.Errorf("%s was sent though the caller chose nothing", key)
		}
	}

	if _, err := c.CatalogItems(context.Background(), testSignIn(), "ns", []string{"a"}, CatalogParams{DLCDetails: true}); err != nil {
		t.Fatal(err)
	}
	if q := f.seen()[1].Query; q.Get("includeDLCDetails") != "true" || q.Has("includeMainGameDetails") {
		t.Errorf("params sent: %s", q.Encode())
	}
	if raw := f.seen()[1].RawQuery; raw != "includeDLCDetails=true&id=a" {
		t.Errorf("the address ends in ?%s", raw)
	}
}

func TestCatalogItemsSplitsManyIDsOverRequests(t *testing.T) {
	// Ids as long as Epic's: 32 characters.
	ids := make([]string, 1000)
	for i := range ids {
		ids[i] = fmt.Sprintf("%032d", i)
	}
	c, f := newFake(t, func(w http.ResponseWriter, r request) {
		// Epic answered an address of 15,988 bytes and refused one of 16,708.
		if r.URLLen > 15988 {
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(http.StatusRequestURITooLong)
			return
		}
		out := map[string]json.RawMessage{}
		for _, id := range r.Query["id"] {
			out[id] = json.RawMessage(`{"id":"` + id + `","namespace":"ns"}`)
		}
		answer(w, http.StatusOK, out)
	})

	items, err := c.CatalogItems(context.Background(), testSignIn(), "0123456789abcdef0123456789abcdef", ids, CatalogParams{Country: "US", Locale: "en"})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != len(ids) {
		t.Errorf("got %d items for %d ids", len(items), len(ids))
	}
	seen := f.seen()
	if len(seen) < 2 || len(seen) > 4 {
		t.Errorf("%d requests were made for 1000 ids, want about 3", len(seen))
	}
	asked := map[string]int{}
	for _, r := range seen {
		for _, id := range r.Query["id"] {
			asked[id]++
		}
	}
	for _, id := range ids {
		if asked[id] != 1 {
			t.Fatalf("id %s was asked for %d times", id, asked[id])
		}
	}
}

func TestCatalogItemsKeepsWhatItFetchedWhenARequestFails(t *testing.T) {
	ids := make([]string, 600)
	for i := range ids {
		ids[i] = fmt.Sprintf("%032d", i)
	}
	var requests atomic.Int64
	c, _ := newFake(t, func(w http.ResponseWriter, r request) {
		if requests.Add(1) > 1 {
			epicError(w, http.StatusInternalServerError, "errors.com.epicgames.common.server_error", 1000, "Sorry")
			return
		}
		out := map[string]json.RawMessage{}
		for _, id := range r.Query["id"] {
			out[id] = json.RawMessage(`{"id":"` + id + `"}`)
		}
		answer(w, http.StatusOK, out)
	})
	items, err := c.CatalogItems(context.Background(), testSignIn(), "ns", ids, CatalogParams{})
	if err == nil {
		t.Fatal("no error, though the second request failed")
	}
	if len(items) == 0 || len(items) >= len(ids) {
		t.Errorf("got %d items with the error, want those of the first request", len(items))
	}
}

const offerJSON = `{"id":"offer%d","namespace":"ns","title":"Offer","title4Sort":"offer","internalName":"offer","description":"d",
	"longDescription":"long","offerType":"BASE_GAME","status":"ACTIVE","urlSlug":"offer","seller":{"id":"s1","name":"Seller"},
	"developerDisplayName":"Dev","publisherDisplayName":"Pub","categories":[{"path":"games"}],
	"keyImages":[{"type":"OfferImageWide","url":"https://example.com/o.png","width":1,"height":1,"size":1,"md5":"m","uploadedDate":"2026-01-02T15:04:05.678Z"}],
	"customAttributes":{"a":{"type":"STRING","value":"v","objValue":"v"}},"tags":[1203,9547],"supportedPlatforms":["Windows"],
	"items":[{"id":"audience1","namespace":"ns","title":"internal","categories":[{"path":"audience"},{"path":"public"}],"entitlementType":"AUDIENCE","releaseInfo":[]}],
	"creationDate":"2026-01-02T15:04:05.678Z","lastModifiedDate":"2026-01-02T15:04:05.678Z","effectiveDate":"2026-01-02T15:04:05.678Z",
	"viewableDate":"2026-01-02T15:04:05.678Z","releaseDate":"2026-01-02T15:04:05.678Z",
	"basePrice":1999,"basePriceCurrencyCode":"USD","currentPrice":14900,"price":14900,"recurringPrice":0,"currencyCode":"DKK",
	"currencyDecimals":2,"vatIncluded":true,"priceTier":"t","isCodeRedemptionOnly":false,"isFeatured":false,"unsearchable":false,
	"purchaseLimit":-1,"freeDays":0,"externalLinks":[],"platformWhitelist":[],"platformBlacklist":[],"approximateReleasePlan":{}}`

func TestOffersReadsEveryPage(t *testing.T) {
	const total = 1002
	c, f := newFake(t, func(w http.ResponseWriter, r request) {
		start, _ := strconv.Atoi(r.Query.Get("start"))
		count, _ := strconv.Atoi(r.Query.Get("count"))
		var list []string
		for i := start; i < min(start+count, total); i++ {
			list = append(list, fmt.Sprintf(offerJSON, i))
		}
		answer(w, http.StatusOK, fmt.Sprintf(`{"elements":[%s],"paging":{"start":%d,"count":%d,"total":%d}}`,
			strings.Join(list, ","), start, count, total))
	})

	offers, err := c.Offers(context.Background(), testSignIn(), "ns", OfferParams{Country: "DK", Locale: "da"})
	if err != nil {
		t.Fatal(err)
	}
	if len(offers) != total {
		t.Fatalf("got %d offers, want %d", len(offers), total)
	}
	seen := f.seen()
	if len(seen) != 2 {
		t.Fatalf("%d requests were made, want 2", len(seen))
	}
	if seen[0].Path != "/catalog/api/shared/namespace/ns/offers" || seen[0].Query.Get("country") != "DK" || seen[0].Query.Get("locale") != "da" ||
		seen[0].Query.Get("count") != "1000" || seen[1].Query.Get("start") != "1000" {
		t.Errorf("asked for %s?%s then ?%s", seen[0].Path, seen[0].Query.Encode(), seen[1].Query.Encode())
	}

	o := offers[0]
	if o.ID != "offer0" || o.OfferType != "BASE_GAME" || o.Seller.Name != "Seller" || o.PublisherDisplayName != "Pub" {
		t.Errorf("the offer decoded wrongly: %+v", o)
	}
	if o.BasePrice != 1999 || o.BasePriceCurrencyCode != "USD" || o.CurrentPrice != 14900 || o.CurrencyCode != "DKK" || !o.VATIncluded || o.CurrencyDecimals != 2 {
		t.Errorf("the prices decoded wrongly: %+v", o)
	}
	if len(o.Tags) != 2 || o.Tags[0] != 1203 || len(o.Items) != 1 || o.Items[0].EntitlementType != "AUDIENCE" {
		t.Errorf("tags and items decoded wrongly: %+v %+v", o.Tags, o.Items)
	}
	if o.PurchaseLimit == nil || *o.PurchaseLimit != -1 || o.ExpiryDate != nil || o.ReleaseDate == nil || o.EffectiveDate.Year() != 2026 {
		t.Errorf("the optional fields decoded wrongly")
	}
	if o.ReleaseDate.Sub(o.CreationDate) != 0 || o.CreationDate.Location() != time.UTC {
		t.Errorf("dates decoded wrongly: %v %v", o.ReleaseDate, o.CreationDate)
	}
	if !json.Valid(o.Raw) {
		t.Errorf("Raw is not the offer Epic sent")
	}
}

func TestOffersOfANamespaceWithNone(t *testing.T) {
	c, f := newFake(t, func(w http.ResponseWriter, r request) {
		answer(w, http.StatusOK, `{"elements":[],"paging":{"start":0,"count":1000,"total":0}}`)
	})
	offers, err := c.Offers(context.Background(), testSignIn(), "ns", OfferParams{})
	if err != nil || len(offers) != 0 {
		t.Errorf("offers = %v, err = %v", offers, err)
	}
	if q := f.seen()[0].Query; q.Has("country") || q.Has("locale") {
		t.Errorf("country or locale was sent though the caller chose none: %s", q.Encode())
	}
	if len(f.seen()) != 1 {
		t.Errorf("%d requests were made", len(f.seen()))
	}
}

func TestOffersKeepObjValueAsEpicSentIt(t *testing.T) {
	c, _ := newFake(t, func(w http.ResponseWriter, _ request) {
		answer(w, http.StatusOK, `{"elements":[
			{"id":"offer0","namespace":"ns","customAttributes":{
				"contentNotes":{"type":"JSON","value":"{\"summary\":\"s\"}","objValue":{"summary":"s"}},
				"plain":{"type":"STRING","value":"v"}}},
			{"id":"offer1","namespace":"ns","customAttributes":{"a":{"type":"STRING","value":"v","objValue":"v"}}}
			],"paging":{"start":0,"count":1000,"total":2}}`)
	})

	offers, err := c.Offers(context.Background(), testSignIn(), "ns", OfferParams{Country: "DK", Locale: "da"})
	if err != nil {
		t.Fatal(err)
	}
	if len(offers) != 2 {
		t.Fatalf("got %d offers, want 2", len(offers))
	}
	if got, want := string(offers[0].CustomAttributes["contentNotes"].ObjValue), `{"summary":"s"}`; got != want {
		t.Errorf("an object objValue is %s, want %s", got, want)
	}
	if got, want := string(offers[1].CustomAttributes["a"].ObjValue), `"v"`; got != want {
		t.Errorf("a string objValue is %s, want %s", got, want)
	}
	if got := offers[0].CustomAttributes["plain"].ObjValue; len(got) != 0 {
		t.Errorf("an attribute without objValue has ObjValue %s, want none", got)
	}
}
