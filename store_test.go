package epicgames

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// store makes a fake whose GraphQL service answers with respond, and checks
// on every request that it is one the store accepts.
func store(t *testing.T, respond func(query string, variables map[string]any) (status int, body string), opts ...Option) (*Client, *fake) {
	t.Helper()
	return newFake(t, func(w http.ResponseWriter, r request) {
		if r.Method != http.MethodPost || r.Path != "/graphql" {
			t.Errorf("the store was asked with %s %s", r.Method, r.Path)
		}
		if got := r.Header.Get("User-Agent"); got != LauncherIdentity().StoreUserAgent {
			t.Errorf("the store got User-Agent %q, want the store's own", got)
		}
		if got := r.Header.Get("Content-Type"); got != "application/json" {
			t.Errorf("Content-Type = %q", got)
		}
		query, variables := r.graphql(t)
		checkStoreLimits(t, query)
		status, body := respond(query, variables)
		answer(w, status, body)
	}, opts...)
}

// perAlias builds the data of an aliased query: one answer per alias, made
// by each from the alias's number.
func perAlias(top, query string, each func(i int) string) string {
	parts := make([]string, aliases(query))
	for i := range parts {
		parts[i] = fmt.Sprintf(`"n%d":%s`, i, each(i))
	}
	return fmt.Sprintf(`{"data":{%q:{%s}}}`, top, strings.Join(parts, ","))
}

const noAchievements = `{"productId":null,"sandboxId":null,"totalAchievements":null,"totalProductXP":null,"platinumRarity":null,"achievementSets":[],"achievements":null}`

func TestAchievementTotalsAsksForManyGamesInFewRequests(t *testing.T) {
	namespaces := names("ns", 130)
	c, f := store(t, func(query string, v map[string]any) (int, string) {
		if strings.Contains(query, "achievement {") {
			t.Errorf("the totals were asked for with every achievement: %s", query[:200])
		}
		return http.StatusOK, perAlias("Achievement", query, func(i int) string {
			ns := v[fmt.Sprintf("sandboxId%d", i)].(string)
			if strings.HasSuffix(ns, "7") {
				return noAchievements
			}
			return fmt.Sprintf(`{"productId":"product-of-%s","sandboxId":%q,"totalAchievements":12,"totalProductXP":1000,
				"platinumRarity":{"percent":1.5},
				"achievementSets":[{"achievementSetId":"set","isBase":true,"totalAchievements":12,"totalXP":1000}]}`, ns, ns)
		})
	})

	// No sign-in: Epic answers a game's achievements without one.
	games, err := c.AchievementTotals(context.Background(), SignIn{}, namespaces)
	if err != nil {
		t.Fatal(err)
	}
	seen := f.seen()
	if len(seen) != 3 {
		t.Errorf("%d requests were made for 130 games, want 3 of at most 60", len(seen))
	}
	if query, _ := seen[0].graphql(t); aliases(query) != 60 {
		t.Errorf("the first request asks for %d games, want the store's most: 60", aliases(query))
	}
	for _, r := range seen {
		if r.Header.Get("Authorization") != "" {
			t.Errorf("an Authorization header was sent without a sign-in")
		}
	}
	if len(games) != 130 {
		t.Fatalf("the answer has %d keys, want one for each of the 130 namespaces", len(games))
	}
	g := games["ns-64"]
	if g == nil || g.ProductID != "product-of-ns-64" || g.SandboxID != "ns-64" || g.TotalAchievements != 12 || g.TotalProductXP != 1000 {
		t.Fatalf("ns-64 decoded wrongly: %+v", g)
	}
	if g.PlatinumRarity == nil || g.PlatinumRarity.Percent != 1.5 || len(g.AchievementSets) != 1 || !g.AchievementSets[0].IsBase {
		t.Errorf("rarity and sets decoded wrongly: %+v", g)
	}
	if g.Achievements != nil {
		t.Errorf("the totals came with achievements")
	}
	if got, ok := games["ns-7"]; !ok || got != nil {
		t.Errorf("a game without achievements must be a nil value under its key; got %v, present %v", got, ok)
	}
}

func TestAchievementsGivesEveryAchievementInTheLocaleAskedFor(t *testing.T) {
	c, f := store(t, func(query string, v map[string]any) (int, string) {
		if v["locale"] != "de" {
			t.Errorf("locale sent: %v", v["locale"])
		}
		return http.StatusOK, perAlias("Achievement", query, func(i int) string {
			return `{"productId":"p","sandboxId":"s","totalAchievements":2,"totalProductXP":150,"platinumRarity":{"percent":0.5},
				"achievementSets":[{"achievementSetId":"set","isBase":true,"totalAchievements":2,"totalXP":150}],
				"achievements":[
					{"achievement":{"name":"first","sandboxId":"s","deploymentId":"d","achievementSetId":"set","isBase":true,"hidden":false,
						"unlockedDisplayName":"Erster","lockedDisplayName":"Erster","unlockedDescription":"Tu es","lockedDescription":"Tu es",
						"flavorText":"","unlockedIconId":"u","lockedIconId":"l","unlockedIconLink":"https://example.com/u.png",
						"lockedIconLink":"https://example.com/l.png","XP":50,"tier":{"name":"silver","hexColor":"#aaa","min":50,"max":99},
						"rarity":{"percent":42.1}}},
					{"achievement":{"name":"secret","sandboxId":"s","deploymentId":"d","achievementSetId":"set","isBase":true,"hidden":true,
						"unlockedDisplayName":"Geheim","lockedDisplayName":"","unlockedDescription":"Psst","lockedDescription":"",
						"flavorText":"","unlockedIconId":"u","lockedIconId":"l","unlockedIconLink":"","lockedIconLink":"","XP":100,
						"tier":{"name":"gold","hexColor":"#ff0","min":100,"max":200},"rarity":{"percent":3}}}
				]}`
		})
	})

	games, err := c.Achievements(context.Background(), SignIn{}, "de", names("ns", 100))
	if err != nil {
		t.Fatal(err)
	}
	if n := len(f.seen()); n != 3 {
		t.Errorf("%d requests were made for 100 games, want 3 of at most 35", n)
	}
	// Epic answered 35 games with every achievement and refused 37.
	if query, _ := f.seen()[0].graphql(t); aliases(query) != 35 {
		t.Errorf("the first request asks for %d games, want 35", aliases(query))
	}
	g := games["ns-99"]
	if g == nil || len(g.Achievements) != 2 {
		t.Fatalf("ns-99: %+v", g)
	}
	first, secret := g.Achievements[0], g.Achievements[1]
	if first.Name != "first" || first.UnlockedDisplayName != "Erster" || first.XP != 50 || first.Tier == nil || first.Tier.Name != "silver" ||
		first.Tier.Max != 99 || first.Rarity == nil || first.Rarity.Percent != 42.1 || first.UnlockedIconLink == "" {
		t.Errorf("the first achievement decoded wrongly: %+v", first)
	}
	if !secret.Hidden || secret.LockedDisplayName != "" || secret.UnlockedDisplayName != "Geheim" {
		t.Errorf("the hidden achievement decoded wrongly: %+v", secret)
	}
}

func TestAchievementsKeepsWhatItFetchedWhenARequestFails(t *testing.T) {
	var requests atomic.Int64
	c, _ := store(t, func(query string, v map[string]any) (int, string) {
		if requests.Add(1) == 2 {
			return http.StatusInternalServerError, `{"errors":[{"message":"Invalid request","correlationId":"c","stack":null,"status":500}]}`
		}
		return http.StatusOK, perAlias("Achievement", query, func(int) string { return noAchievements })
	})
	games, err := c.AchievementTotals(context.Background(), SignIn{}, names("ns", 130))
	var e *Error
	if !errors.As(err, &e) || e.Status != 500 || len(e.GraphQL) != 1 || e.GraphQL[0].Message != "Invalid request" {
		t.Fatalf("err = %v, want the store's error", err)
	}
	if errors.Is(err, ErrUnexpectedAnswer) {
		t.Errorf("the store's own error is taken for an unexpected answer")
	}
	if len(games) != 60 {
		t.Errorf("got %d games with the error, want the first request's 60", len(games))
	}
}

func TestAchievementTotalsLeavesOutTheGamesEpicFailedFor(t *testing.T) {
	c, f := store(t, func(query string, v map[string]any) (int, string) {
		data := perAlias("Achievement", query, func(i int) string {
			if v["sandboxId0"] == "ns-0" && (i == 4 || i == 9) {
				return "null"
			}
			return noAchievements
		})
		if v["sandboxId0"] == "ns-0" {
			data = strings.TrimSuffix(data, "}") + `,"errors":[
				{"message":"socket hang up","path":["Achievement","n4"],"status":500},
				{"message":"socket hang up","path":["Achievement","n9","achievementSets"],"status":500}]}`
		}
		return http.StatusOK, data
	})
	games, err := c.AchievementTotals(context.Background(), SignIn{}, names("ns", 130))
	var e *Error
	if !errors.As(err, &e) || len(e.GraphQL) != 2 || e.GraphQL[0].Path[1] != "n4" {
		t.Fatalf("err = %v, want Epic's two errors", err)
	}
	checkKind(t, err, ErrPartial)
	if len(games) != 128 {
		t.Errorf("got %d games, want all but the two Epic failed for", len(games))
	}
	for _, ns := range []string{"ns-4", "ns-9"} {
		if _, ok := games[ns]; ok {
			t.Errorf("%s has an entry, as if Epic had answered for it", ns)
		}
	}
	if _, ok := games["ns-129"]; !ok {
		t.Errorf("the asking did not go on past the request that partly failed")
	}
	if n := len(f.seen()); n != 3 {
		t.Errorf("%d requests were made, want 3", n)
	}
}

// failingGames is a store that fails for the games in failing, each with the
// status given, and has no achievements for the rest.
func failingGames(t *testing.T, failing map[string]int) *Client {
	t.Helper()
	c, _ := store(t, func(query string, v map[string]any) (int, string) {
		var entries []string
		data := perAlias("Achievement", query, func(i int) string {
			status, fails := failing[v[fmt.Sprintf("sandboxId%d", i)].(string)]
			if !fails {
				return noAchievements
			}
			entries = append(entries, fmt.Sprintf(`{"message":"failed","path":["Achievement","n%d"],"status":%d}`, i, status))
			return "null"
		})
		if len(entries) > 0 {
			data = strings.TrimSuffix(data, "}") + `,"errors":[` + strings.Join(entries, ",") + `]}`
		}
		return http.StatusOK, data
	})
	return c
}

func TestAPartialAnswerWithA404IsNotNotFound(t *testing.T) {
	c := failingGames(t, map[string]int{"ns-1": 404})
	games, err := c.AchievementTotals(context.Background(), SignIn{}, names("ns", 3))
	checkKind(t, err, ErrPartial)
	if len(games) != 2 {
		t.Errorf("got %d games, want the two Epic answered for", len(games))
	}
}

func TestAPartialAnswerCanBeSpreadOverRequests(t *testing.T) {
	// Epic fails for all of the first request's 60 games and none of the
	// second's.
	failing := map[string]int{}
	for _, ns := range names("ns", 60) {
		failing[ns] = 404
	}
	c := failingGames(t, failing)
	games, err := c.AchievementTotals(context.Background(), SignIn{}, names("ns", 61))
	checkKind(t, err, ErrPartial)
	if len(games) != 1 {
		t.Errorf("got %d games, want the one Epic answered for", len(games))
	}
}

func TestACallEpicFailedForAltogetherIsNotAPartialAnswer(t *testing.T) {
	tests := []struct {
		name    string
		failing map[string]int
		want    Sentinel
	}{
		{"every status is 404", map[string]int{"ns-0": 404, "ns-1": 404}, ErrNotFound},
		{"the statuses are mixed", map[string]int{"ns-0": 404, "ns-1": 500}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			games, err := failingGames(t, tt.failing).AchievementTotals(context.Background(), SignIn{}, names("ns", 2))
			checkKind(t, err, tt.want)
			var e *Error
			if !errors.As(err, &e) || len(e.GraphQL) != 2 {
				t.Errorf("err = %v, want Epic's two entries", err)
			}
			if len(games) != 0 {
				t.Errorf("got %d games, want none", len(games))
			}
		})
	}
}

func TestAGameMissingFromTheAnswerIsUnexpected(t *testing.T) {
	c, _ := store(t, func(query string, v map[string]any) (int, string) {
		return http.StatusOK, `{"data":{"Achievement":{"n0":` + noAchievements + `}}}`
	})
	games, err := c.AchievementTotals(context.Background(), SignIn{}, names("ns", 3))
	checkKind(t, err, ErrUnexpectedAnswer)
	if _, ok := games["ns-0"]; !ok || len(games) != 1 {
		t.Errorf("got %v, want the one game Epic answered for", games)
	}
}

func TestPlayerAchievements(t *testing.T) {
	c, f := store(t, func(query string, v map[string]any) (int, string) {
		if v["epicAccountId"] != "account-1" {
			t.Errorf("account id sent: %v", v["epicAccountId"])
		}
		return http.StatusOK, perAlias("PlayerAchievement", query, func(i int) string {
			switch v[fmt.Sprintf("sandboxId%d", i)] {
			case "played":
				return `{"records":[{"epicAccountId":"account-1","sandboxId":"played","totalUnlocked":1,"totalXP":10,
					"achievementSets":[{"achievementSetId":"base","isBase":true,"totalUnlocked":1,"totalXP":10},
						{"achievementSetId":"dlc","isBase":false,"totalUnlocked":0,"totalXP":0}],
					"playerAwards":[],
					"playerAchievements":[{"playerAchievement":{"achievementName":"first","achievementSetId":"base","isBase":true,
						"unlocked":true,"unlockDate":"2026-01-02T15:04:05.678Z","progress":1,"XP":10,"epicAccountId":"account-1","sandboxId":"played"}}]}]}`
			case "empty":
				return `{"records":[{"epicAccountId":"account-1","sandboxId":"empty","totalUnlocked":0,"totalXP":0,
					"achievementSets":[{"achievementSetId":"base","isBase":true,"totalUnlocked":0,"totalXP":0}],"playerAwards":[],"playerAchievements":[]}]}`
			default:
				return `{"records":null}`
			}
		})
	})

	records, err := c.PlayerAchievements(context.Background(), testSignIn(), []string{"played", "never", "empty"})
	if err != nil {
		t.Fatal(err)
	}
	if got := f.seen()[0].Header.Get("Authorization"); got != "bearer access-1" {
		t.Errorf("Authorization = %q", got)
	}
	if len(records) != 3 {
		t.Fatalf("the answer has %d keys, want one for each namespace", len(records))
	}
	if got, ok := records["never"]; !ok || got != nil {
		t.Errorf("no record must be a nil value under its key; got %v, present %v", got, ok)
	}
	played := records["played"]
	if len(played) != 1 || played[0].TotalUnlocked != 1 || played[0].TotalXP != 10 || len(played[0].AchievementSets) != 2 {
		t.Fatalf("the record decoded wrongly: %+v", played)
	}
	a := played[0].PlayerAchievements
	if len(a) != 1 || a[0].AchievementName != "first" || !a[0].Unlocked || a[0].Progress != 1 || a[0].XP != 10 ||
		a[0].UnlockDate == nil || !a[0].UnlockDate.Equal(time.Date(2026, 1, 2, 15, 4, 5, 678e6, time.UTC)) {
		t.Errorf("the achievement decoded wrongly: %+v", a)
	}
	if empty := records["empty"]; len(empty) != 1 || empty[0].TotalUnlocked != 0 || len(empty[0].PlayerAchievements) != 0 {
		t.Errorf("a record that holds nothing is still a record: %+v", empty)
	}
}

func TestPlayerAchievementTotalsLeavesTheAchievementsOut(t *testing.T) {
	c, f := store(t, func(query string, v map[string]any) (int, string) {
		if strings.Contains(query, "playerAchievements") {
			t.Errorf("the totals were asked for with every achievement")
		}
		return http.StatusOK, perAlias("PlayerAchievement", query, func(int) string {
			return `{"records":[{"epicAccountId":"account-1","sandboxId":"s","totalUnlocked":3,"totalXP":30,"achievementSets":[],"playerAwards":[]}]}`
		})
	})
	records, err := c.PlayerAchievementTotals(context.Background(), testSignIn(), names("ns", 120))
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 120 || records["ns-119"][0].TotalUnlocked != 3 || records["ns-119"][0].PlayerAchievements != nil {
		t.Errorf("the totals decoded wrongly: %d keys, %+v", len(records), records["ns-119"])
	}
	if n := len(f.seen()); n < 2 || n > 3 {
		t.Errorf("%d requests were made for 120 games", n)
	}
}

func TestProfile(t *testing.T) {
	c, _ := store(t, func(query string, v map[string]any) (int, string) {
		if v["id"] == "nobody" {
			return http.StatusOK, `{"data":{"PlayerProfile":{"playerProfile":null}},"errors":[{"message":"ProfileQuery/playerProfile: Request failed with status code 404",
				"path":["PlayerProfile","playerProfile"],"status":404,"correlationId":"c","serviceResponse":"{}","stack":null}]}`
		}
		return http.StatusOK, `{"data":{"PlayerProfile":{"playerProfile":{"epicAccountId":"account-2","displayName":"Other",
			"avatar":{"small":"https://example.com/s.png","medium":"https://example.com/m.png","large":"https://example.com/l.png"},"privacy":null}}}}`
	})

	p, err := c.Profile(context.Background(), testSignIn(), "account-2")
	if err != nil {
		t.Fatal(err)
	}
	if p.EpicAccountID != "account-2" || p.DisplayName != "Other" || p.Avatar == nil || p.Avatar.Large == "" {
		t.Errorf("the profile decoded wrongly: %+v", p)
	}
	if p.Privacy != nil {
		t.Errorf("privacy is given to the owner only, and must be nil for anyone else")
	}

	_, err = c.Profile(context.Background(), testSignIn(), "nobody")
	checkKind(t, err, ErrNotFound)
}

func TestProfileAchievementsIsARecordOrAReason(t *testing.T) {
	c, _ := store(t, func(query string, v map[string]any) (int, string) {
		if v["pid"] != "product-1" {
			t.Errorf("the game must be named by product id; sent %v", v["pid"])
		}
		wrap := func(inner string) string {
			return `{"data":{"PlayerProfile":{"playerProfile":{"productAchievements":` + inner + `}}}}`
		}
		switch v["id"] {
		case "public":
			return http.StatusOK, wrap(`{"__typename":"PlayerProductAchievementsResponseSuccess","data":{"epicAccountId":"public","sandboxId":"s",
				"totalUnlocked":2,"totalXP":20,"achievementSets":[],"playerAwards":[],
				"playerAchievements":[{"playerAchievement":{"achievementName":"a","unlocked":true,"unlockDate":"2026-01-02T15:04:05.678Z","XP":10}},
					{"playerAchievement":{"achievementName":"b","unlocked":true,"unlockDate":"2026-01-02T15:04:05.678Z","XP":10}}]}}`)
		case "private":
			return http.StatusOK, wrap(`{"__typename":"ServiceError","message":"Request failed with status code 403"}`)
		default:
			return http.StatusOK, wrap(`{"__typename":"ServiceError","message":"Request failed with status code 404"}`)
		}
	})

	got, err := c.ProfileAchievements(context.Background(), SignIn{}, "public", "product-1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Record == nil || got.Record.TotalUnlocked != 2 || len(got.Record.PlayerAchievements) != 2 || got.Record.PlayerAchievements[1].AchievementName != "b" {
		t.Errorf("the record decoded wrongly: %+v", got.Record)
	}
	for id, want := range map[string]string{"private": "Request failed with status code 403", "unplayed": "Request failed with status code 404"} {
		got, err := c.ProfileAchievements(context.Background(), SignIn{}, id, "product-1")
		if err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		if got.Record != nil || got.Message != want {
			t.Errorf("%s: record %v, message %q, want no record and %q", id, got.Record, got.Message, want)
		}
	}
}

func TestProfileAchievementTotalsLeavesTheAchievementsOut(t *testing.T) {
	c, f := store(t, func(query string, v map[string]any) (int, string) {
		return http.StatusOK, `{"data":{"PlayerProfile":{"playerProfile":{"productAchievements":{"data":{"epicAccountId":"public",
			"sandboxId":"s","totalUnlocked":2,"totalXP":20,"achievementSets":[],"playerAwards":[]}}}}}}`
	})
	got, err := c.ProfileAchievementTotals(context.Background(), SignIn{}, "public", "product-1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Record == nil || got.Record.TotalUnlocked != 2 || got.Record.PlayerAchievements != nil {
		t.Errorf("the record decoded wrongly: %+v", got.Record)
	}
	if query, _ := f.seen()[0].graphql(t); strings.Contains(query, "playerAchievement {") || !strings.Contains(query, "totalUnlocked") {
		t.Errorf("the totals were asked for with every achievement: %s", query)
	}
}

const priceJSON = `{"id":%q,"namespace":"ns","price":{"totalPrice":{"originalPrice":5900,"discountPrice":2950,"discount":2950,"currencyCode":"DKK"}}}`

func TestStorePricesAllowsAMissingOffer(t *testing.T) {
	refs := make([]OfferRef, 70)
	for i := range refs {
		refs[i] = OfferRef{Namespace: "ns", ID: fmt.Sprintf("offer-%d", i)}
	}
	refs[3].ID = "gone"
	c, f := store(t, func(query string, v map[string]any) (int, string) {
		if v["country"] != "DK" {
			t.Errorf("country sent: %v", v["country"])
		}
		data := perAlias("Catalog", query, func(i int) string {
			id := v[fmt.Sprintf("id%d", i)].(string)
			if id == "gone" {
				return "null"
			}
			return fmt.Sprintf(priceJSON, id)
		})
		if v["id3"] == "gone" {
			data = strings.TrimSuffix(data, "}") + `,"errors":[{"message":"CatalogQuery/catalogOffer: Request failed with status code 404",
				"path":["Catalog","n3"],"status":404,"correlationId":"c","serviceResponse":"{}","stack":null}]}`
		}
		return http.StatusOK, data
	})

	offers, err := c.StorePrices(context.Background(), SignIn{}, "DK", refs)
	if err != nil {
		t.Fatalf("an offer Epic does not have must not fail the rest: %v", err)
	}
	if len(offers) != len(refs) {
		t.Fatalf("got %d entries for %d offers", len(offers), len(refs))
	}
	for i, ref := range refs {
		o, ok := offers[ref]
		switch {
		case !ok:
			t.Fatalf("offer %d has no entry", i)
		case i == 3:
			if o != nil {
				t.Errorf("the missing offer is not nil: %+v", o)
			}
		case o == nil || o.ID != ref.ID:
			t.Fatalf("entry %d is %+v, want offer %s", i, o, ref.ID)
		}
	}
	p := offers[refs[0]].Price
	if p == nil || p.TotalPrice.OriginalPrice != 5900 || p.TotalPrice.DiscountPrice != 2950 || p.TotalPrice.Discount != 2950 || p.TotalPrice.CurrencyCode != "DKK" {
		t.Errorf("the price decoded wrongly: %+v", p)
	}
	if n := len(f.seen()); n != 2 {
		t.Errorf("%d requests were made for 70 offers, want 2", n)
	}
	if f.seen()[0].Header.Get("Authorization") != "" {
		t.Errorf("an Authorization header was sent without a sign-in")
	}
}

func TestStorePricesWithAnEmptyCountryLeavesTheAnswerToEpic(t *testing.T) {
	c, f := store(t, func(query string, _ map[string]any) (int, string) {
		return http.StatusOK, perAlias("Catalog", query, func(int) string { return `{"id":"offer-1","namespace":"ns","price":null}` })
	})
	if _, err := c.StorePrices(context.Background(), SignIn{}, "", []OfferRef{{Namespace: "ns", ID: "offer-1"}}); err != nil {
		t.Fatal(err)
	}
	if n := len(f.seen()); n != 1 {
		t.Fatalf("%d requests were made, want 1", n)
	}
	query, variables := f.seen()[0].graphql(t)
	if !strings.Contains(query, "price(country: $country)") {
		t.Errorf("the query does not ask for the price in the country given: %s", query)
	}
	declared, body, _ := strings.Cut(query, "{")
	for _, used := range regexp.MustCompile(`\$\w+`).FindAllString(body, -1) {
		if !strings.Contains(declared, used+": String!") {
			t.Errorf("the query uses %s without declaring it: %s", used, query)
		}
	}
	if country, sent := variables["country"]; !sent || country != "" {
		t.Errorf("country sent: %v (sent: %t), want an empty string", country, sent)
	}
}

func TestStorePricesLeavesOutAnOfferEpicFailedFor(t *testing.T) {
	refs := []OfferRef{{Namespace: "ns", ID: "a"}, {Namespace: "ns", ID: "b"}}
	c, _ := store(t, func(query string, v map[string]any) (int, string) {
		return http.StatusOK, `{"data":{"Catalog":{"n0":null,"n1":` + fmt.Sprintf(priceJSON, "b") + `}},
			"errors":[{"message":"upstream trouble","path":["Catalog","n0"],"status":500}]}`
	})
	offers, err := c.StorePrices(context.Background(), SignIn{}, "DK", refs)
	var e *Error
	if !errors.As(err, &e) || len(e.GraphQL) != 1 || e.GraphQL[0].Message != "upstream trouble" {
		t.Fatalf("err = %v, want what Epic said about the failure", err)
	}
	checkKind(t, err, ErrPartial)
	if _, ok := offers[refs[0]]; ok {
		t.Errorf("the offer Epic failed for has an entry, as if Epic had answered for it")
	}
	if o := offers[refs[1]]; o == nil || o.ID != "b" {
		t.Errorf("the offer Epic answered for was not kept: %+v", o)
	}
}

const storeOfferJSON = `{"id":"offer-1","namespace":"ns","title":"Offer","description":"d","longDescription":"long","offerType":"BASE_GAME",
	"status":"ACTIVE","productSlug":null,"urlSlug":"offer","url":null,"developer":null,"seller":{"id":"s1","name":"Seller"},
	"effectiveDate":"2026-01-02T15:04:05.678Z","expiryDate":null,"releaseDate":"2026-01-02T15:04:05.678Z","isCodeRedemptionOnly":false,
	"keyImages":[{"type":"OfferImageWide","url":"https://example.com/o.png"}],"items":[{"id":"audience1","namespace":"ns"}],
	"categories":[{"path":"games"}],"tags":[{"id":"1203","name":"Action"}],"customAttributes":[{"key":"k","value":"v"}]%s}`

func TestStoreOffersAsksForAPriceOnlyWithACountry(t *testing.T) {
	c, f := store(t, func(query string, v map[string]any) (int, string) {
		price := ""
		if strings.Contains(query, "price(") {
			price = `,"price":{"totalPrice":{"originalPrice":5900,"discountPrice":5900,"discount":0,"currencyCode":"USD"}}`
		}
		return http.StatusOK, perAlias("Catalog", query, func(int) string { return fmt.Sprintf(storeOfferJSON, price) })
	})
	refs := []OfferRef{{Namespace: "ns", ID: "offer-1"}}

	without, err := c.StoreOffers(context.Background(), SignIn{}, "", refs)
	if err != nil {
		t.Fatal(err)
	}
	if without[refs[0]].Price != nil {
		t.Errorf("a price came though no country was given")
	}
	if _, v := f.seen()[0].graphql(t); len(v) != 2 {
		t.Errorf("variables sent without a country: %v", v)
	}

	with, err := c.StoreOffers(context.Background(), SignIn{}, "US", refs)
	if err != nil {
		t.Fatal(err)
	}
	o := with[refs[0]]
	if o.Price == nil || o.Price.TotalPrice.CurrencyCode != "USD" {
		t.Errorf("the price decoded wrongly: %+v", o.Price)
	}
	if o.Title != "Offer" || o.Seller == nil || o.Seller.Name != "Seller" || o.Developer != "" || o.ExpiryDate != nil || o.ReleaseDate == nil ||
		len(o.Tags) != 1 || o.Tags[0].Name != "Action" || len(o.CustomAttributes) != 1 || o.CustomAttributes[0].Key != "k" || len(o.Items) != 1 {
		t.Errorf("the offer decoded wrongly: %+v", o)
	}
}

func TestAnOfferComesWithItsStorePagesAsEpicGivesThem(t *testing.T) {
	offers := []string{
		`{"id":"offer-0","namespace":"ns","offerMappings":[{"pageSlug":"silk-043af6","pageType":"productHome"},{"pageSlug":"silk-b","pageType":"offer"}]}`,
		`{"id":"offer-1","namespace":"ns","offerMappings":[]}`,
		`{"id":"offer-2","namespace":"ns","offerMappings":null}`,
	}
	c, _ := store(t, func(query string, _ map[string]any) (int, string) {
		if !strings.Contains(query, "offerMappings { pageSlug pageType }") {
			t.Errorf("the query does not ask for the offers' pages: %s", query)
		}
		switch {
		case strings.Contains(query, "searchStore"):
			return http.StatusOK, searchAnswer(0, 40, 3, offers...) + "}"
		case strings.Contains(query, "Wishlist"):
			return http.StatusOK, `{"data":{"Wishlist":{"wishlistItems":{"elements":[{"offer":` +
				strings.Join(offers, `},{"offer":`) + `}]}}}}`
		}
		return http.StatusOK, perAlias("Catalog", query, func(i int) string { return offers[i] })
	})
	for name, read := range offerReaders(c, 3) {
		t.Run(name, func(t *testing.T) {
			got, err := read()
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != 3 {
				t.Fatalf("got %d offers, want 3", len(got))
			}
			want := []StoreOfferMapping{{PageSlug: "silk-043af6", PageType: "productHome"}, {PageSlug: "silk-b", PageType: "offer"}}
			if !slices.Equal(got[0].OfferMappings, want) {
				t.Errorf("the pages are %+v, want %+v", got[0].OfferMappings, want)
			}
			if p := got[1].OfferMappings; p == nil || len(p) != 0 {
				t.Errorf("an empty list gave %#v, want an empty slice that is not nil", p)
			}
			if got[2].OfferMappings != nil {
				t.Errorf("a null gave %#v, want nil", got[2].OfferMappings)
			}
		})
	}
}

// offerReaders are the calls that read offers with their full fields. Each
// gives the offers named offer-0 and on that came, in that order. n is how
// many offers there are to ask for.
func offerReaders(c *Client, n int) map[string]func() ([]*StoreOffer, error) {
	ctx := context.Background()
	pointers := func(offers []StoreOffer) []*StoreOffer {
		out := make([]*StoreOffer, len(offers))
		for i := range offers {
			out[i] = &offers[i]
		}
		return out
	}
	return map[string]func() ([]*StoreOffer, error){
		"StoreOffers": func() ([]*StoreOffer, error) {
			var refs []OfferRef
			for _, id := range names("offer", n) {
				refs = append(refs, OfferRef{Namespace: "ns", ID: id})
			}
			answered, err := c.StoreOffers(ctx, SignIn{}, "", refs)
			var out []*StoreOffer
			for _, ref := range refs {
				if o := answered[ref]; o != nil {
					out = append(out, o)
				}
			}
			return out, err
		},
		"StoreSearchPage": func() ([]*StoreOffer, error) {
			page, err := c.StoreSearchPage(ctx, SignIn{}, StoreSearchParams{Details: true}, 0)
			return pointers(page.Offers), err
		},
		"StoreSearch": func() ([]*StoreOffer, error) {
			offers, err := c.StoreSearch(ctx, SignIn{}, StoreSearchParams{Details: true}, 100)
			return pointers(offers), err
		},
		"Wishlist": func() ([]*StoreOffer, error) {
			items, err := c.Wishlist(ctx, testSignIn(), WishlistParams{Offers: true})
			var out []*StoreOffer
			for _, item := range items {
				out = append(out, item.Offer)
			}
			return out, err
		},
	}
}

// fieldError is an error Epic sends for one field of the offer numbered offer.
type fieldError struct {
	offer  int
	field  string
	status int
}

// twoOffers answers a query from any of [offerReaders] with offer-0 and
// offer-1, and with an error for each of failed.
func twoOffers(query string, failed ...fieldError) string {
	offers := []any{`{"id":"offer-0","namespace":"ns","title":"Offer 0"}`, `{"id":"offer-1","namespace":"ns","title":"Offer 1"}`}
	data, path := `{"Catalog":{"n0":%s,"n1":%s}}`, `"Catalog","n%d"`
	switch {
	case strings.Contains(query, "searchStore"):
		data = `{"Catalog":{"searchStore":{"elements":[%s,%s],"paging":{"start":0,"count":40,"total":2}}}}`
		path = `"Catalog","searchStore","elements",%d`
	case strings.Contains(query, "Wishlist"):
		data = `{"Wishlist":{"wishlistItems":{"elements":[{"offer":%s},{"offer":%s}]}}}`
		path = `"Wishlist","wishlistItems","elements",%d,"offer"`
	}
	entries := make([]string, len(failed))
	for i, e := range failed {
		entries[i] = fmt.Sprintf(`{"message":"CatalogOffer/%s: Request failed with status code %d","path":[%s,%q],"status":%d}`,
			e.field, e.status, fmt.Sprintf(path, e.offer), e.field, e.status)
	}
	return `{"data":` + fmt.Sprintf(data, offers...) + `,"errors":[` + strings.Join(entries, ",") + `]}`
}

func TestAnOfferWithoutAStorePageIsNotAFailure(t *testing.T) {
	c, _ := store(t, func(query string, _ map[string]any) (int, string) {
		return http.StatusOK, twoOffers(query, fieldError{0, "offerMappings", 404}, fieldError{1, "offerMappings", 404})
	})
	for name, read := range offerReaders(c, 2) {
		t.Run(name, func(t *testing.T) {
			got, err := read()
			if err != nil {
				t.Errorf("err = %v, want none: Epic answered that the offers have no page", err)
			}
			if len(got) != 2 || got[0].Title != "Offer 0" || got[1].Title != "Offer 1" {
				t.Errorf("got %+v, want both offers with their other fields", got)
			}
		})
	}
}

func TestOnlyA404ForItsStorePagesIsNoFailureOfAnOffer(t *testing.T) {
	for _, failure := range []fieldError{{0, "offerMappings", 500}, {0, "tags", 404}} {
		c, _ := store(t, func(query string, _ map[string]any) (int, string) {
			return http.StatusOK, twoOffers(query, fieldError{1, "offerMappings", 404}, failure)
		})
		for name, read := range offerReaders(c, 2) {
			t.Run(fmt.Sprintf("%s %s %d", name, failure.field, failure.status), func(t *testing.T) {
				got, err := read()
				checkKind(t, err, ErrPartial)
				var e *Error
				if !errors.As(err, &e) || len(e.GraphQL) != 1 || e.GraphQL[0].Status != failure.status ||
					!strings.Contains(e.GraphQL[0].Message, failure.field) {
					t.Errorf("err = %+v, want the one failure and not the offer without a page", e)
				}
				if len(got) == 0 || got[len(got)-1].ID != "offer-1" {
					t.Errorf("got %+v, want the offer without a page kept", got)
				}
			})
		}
	}
}

func TestStoreOffersTellsAnOfferWithoutAPageFromOneEpicDoesNotHave(t *testing.T) {
	c, _ := store(t, func(string, map[string]any) (int, string) {
		return http.StatusOK, `{"data":{"Catalog":{
				"n0":{"id":"offer-0","namespace":"ns","title":"No page","offerMappings":null},
				"n1":{"id":"offer-1","namespace":"ns","title":"Page","offerMappings":[{"pageSlug":"page-1","pageType":"offer"}]},
				"n2":null}},
			"errors":[
				{"message":"CatalogOffer/offerMappings: Request failed with status code 404","path":["Catalog","n0","offerMappings"],"status":404},
				{"message":"CatalogQuery/catalogOffer: Request failed with status code 404","path":["Catalog","n2"],"status":404}]}`
	})
	refs := []OfferRef{{"ns", "offer-0"}, {"ns", "offer-1"}, {"ns", "offer-2"}}
	offers, err := c.StoreOffers(context.Background(), SignIn{}, "", refs)
	if err != nil {
		t.Fatal(err)
	}
	if o := offers[refs[0]]; o == nil || o.Title != "No page" || o.OfferMappings != nil {
		t.Errorf("the offer without a page is %+v", o)
	}
	if o := offers[refs[1]]; o == nil || len(o.OfferMappings) != 1 || o.OfferMappings[0].PageSlug != "page-1" {
		t.Errorf("the offer with a page is %+v", o)
	}
	if o, ok := offers[refs[2]]; !ok || o != nil {
		t.Errorf("the offer Epic does not have is %+v (answered for: %v), want nil", o, ok)
	}
}

func TestCallsForLessThanAnOffersDetailsAskForNoStorePages(t *testing.T) {
	c, f := store(t, func(query string, _ map[string]any) (int, string) { return http.StatusOK, twoOffers(query) })
	ctx := context.Background()
	refs := []OfferRef{{"ns", "offer-0"}, {"ns", "offer-1"}}
	_, prices := c.StorePrices(ctx, SignIn{}, "DK", refs)
	_, page := c.StoreSearchPage(ctx, SignIn{}, StoreSearchParams{Country: "DK"}, 0)
	_, search := c.StoreSearch(ctx, SignIn{}, StoreSearchParams{Country: "DK"}, 40)
	_, wishlist := c.Wishlist(ctx, testSignIn(), WishlistParams{Country: "DK"})
	if err := errors.Join(prices, page, search, wishlist); err != nil {
		t.Fatal(err)
	}
	if n := len(f.seen()); n != 4 {
		t.Errorf("%d requests were made, want one a call", n)
	}
	for _, r := range f.seen() {
		if query, _ := r.graphql(t); strings.Contains(query, "offerMappings") {
			t.Errorf("the query asks for pages, which nobody chose: %s", query)
		}
	}
}

func TestWishlist(t *testing.T) {
	c, _ := store(t, func(query string, v map[string]any) (int, string) {
		if !strings.Contains(query, "wishlistItems") || v["country"] != "DK" {
			t.Errorf("asked with %v: %s", v, query)
		}
		offer := fmt.Sprintf(storeOfferJSON, `,"price":{"totalPrice":{"originalPrice":5900,"discountPrice":2950,"discount":2950,"currencyCode":"DKK"}}`)
		return http.StatusOK, `{"data":{"Wishlist":{"wishlistItems":{"elements":[{"id":"w1","offerId":"offer-1","namespace":"ns",
			"created":"2026-01-02T15:04:05.678Z","updated":"2026-01-03T15:04:05.678Z","order":null,"isFirstTime":null,"offer":` + offer + `}]}}}}`
	})
	items, err := c.Wishlist(context.Background(), testSignIn(), WishlistParams{Offers: true, Country: "DK"})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("got %d items", len(items))
	}
	w := items[0]
	if w.ID != "w1" || w.OfferID != "offer-1" || w.Namespace != "ns" || w.Created.Day() != 2 || w.Updated.Day() != 3 {
		t.Errorf("the item decoded wrongly: %+v", w)
	}
	if w.Offer == nil || w.Offer.Title != "Offer" || w.Offer.Price == nil || w.Offer.Price.TotalPrice.DiscountPrice != 2950 {
		t.Errorf("the offer decoded wrongly: %+v", w.Offer)
	}
}

func TestWishlistAsksForOnlyWhatTheCallerChose(t *testing.T) {
	c, f := store(t, func(query string, v map[string]any) (int, string) {
		return http.StatusOK, `{"data":{"Wishlist":{"wishlistItems":{"elements":[{"id":"w1","offerId":"offer-1","namespace":"ns",
			"created":"2026-01-02T15:04:05.678Z","updated":"2026-01-03T15:04:05.678Z","order":null,"isFirstTime":null}]}}}}`
	})
	ctx := context.Background()
	for _, p := range []WishlistParams{{}, {Country: "DK"}, {Offers: true}} {
		items, err := c.Wishlist(ctx, testSignIn(), p)
		if err != nil {
			t.Fatal(err)
		}
		if len(items) != 1 || items[0].OfferID != "offer-1" || items[0].Offer != nil {
			t.Errorf("%+v: the entries decoded wrongly: %+v", p, items)
		}
	}
	bare, _ := f.seen()[0].graphql(t)
	if strings.Contains(bare, "offer {") || strings.Contains(bare, "price(") {
		t.Errorf("the bare entries were asked for with their offers: %s", bare)
	}
	priced, v := f.seen()[1].graphql(t)
	if !strings.Contains(priced, "offer { id namespace price(country: $country)") || strings.Contains(priced, "title") || v["country"] != "DK" {
		t.Errorf("the prices were not asked for alone: %s", priced)
	}
	whole, v := f.seen()[2].graphql(t)
	if !strings.Contains(whole, "longDescription") || strings.Contains(whole, "price(") || len(v) != 0 {
		t.Errorf("the offers were not asked for without prices: %s", whole)
	}
}

func TestAProfileMissingAPieceIsAPartialAnswer(t *testing.T) {
	profile := `{"epicAccountId":"account-2","displayName":"Other","avatar":null,"privacy":null}`
	c, _ := store(t, func(query string, v map[string]any) (int, string) {
		return http.StatusOK, `{"data":{"PlayerProfile":{"playerProfile":` + profile + `}},
			"errors":[{"message":"socket hang up","path":["PlayerProfile","playerProfile","avatar"],"status":500}]}`
	})
	p, err := c.Profile(context.Background(), testSignIn(), "account-2")
	checkKind(t, err, ErrPartial)
	if p.DisplayName != "Other" || p.Avatar != nil {
		t.Errorf("got %+v, want the profile without its picture", p)
	}
	var e *Error
	if !errors.As(err, &e) || len(e.GraphQL) != 1 || e.GraphQL[0].Message != "socket hang up" {
		t.Errorf("err = %v, want what Epic said about the failure", err)
	}

	profile = "null"
	p, err = c.Profile(context.Background(), testSignIn(), "account-2")
	checkKind(t, err, "")
	if p != (Profile{}) {
		t.Errorf("got %+v, want no profile", p)
	}
}

func TestCallsThatGiveNothingWhenTheStoreSendsErrors(t *testing.T) {
	c, _ := store(t, func(query string, v map[string]any) (int, string) {
		var data string
		switch {
		case strings.Contains(query, "myAccount"):
			data = `{"Account":{"myAccount":{"id":"account-1","displayName":"Player One","externalAuths":null}}}`
		case strings.Contains(query, "accounts("):
			data = `{"Account":{"accounts":[{"id":"account-1","displayName":"Player One"},{"id":"account-2","displayName":null}]}}`
		default:
			data = `{"PlayerProfile":{"playerProfile":{"productAchievements":null}}}`
		}
		return http.StatusOK, `{"data":` + data + `,"errors":[{"message":"socket hang up","path":["somewhere"],"status":500}]}`
	})
	ctx := context.Background()

	me, err := c.MyAccount(ctx, testSignIn())
	checkKind(t, err, "")
	if me.ID != "" {
		t.Errorf("MyAccount gave %+v beside the error", me)
	}
	names, err := c.Accounts(ctx, SignIn{}, []string{"account-1", "account-2"})
	checkKind(t, err, "")
	if names != nil {
		t.Errorf("Accounts gave %+v beside the error", names)
	}
	for name, call := range map[string]func(context.Context, SignIn, string, string) (ProfileAchievements, error){
		"ProfileAchievements":      c.ProfileAchievements,
		"ProfileAchievementTotals": c.ProfileAchievementTotals,
	} {
		got, err := call(ctx, SignIn{}, "account-2", "product-1")
		checkKind(t, err, "")
		if got != (ProfileAchievements{}) {
			t.Errorf("%s gave %+v beside the error", name, got)
		}
	}
}

func TestAWishlistMissingAnOfferIsAPartialAnswer(t *testing.T) {
	const entry = `{"id":"w%d","offerId":"offer-%d","namespace":"ns","created":"2026-01-02T15:04:05.678Z","updated":"2026-01-03T15:04:05.678Z","offer":%s}`
	wishlist := `{"elements":[` + fmt.Sprintf(entry, 1, 1, "null") + "," + fmt.Sprintf(entry, 2, 2, `{"id":"offer-2","namespace":"ns","title":"Two"}`) + `]}`
	status := http.StatusInternalServerError
	c, _ := store(t, func(query string, v map[string]any) (int, string) {
		return http.StatusOK, `{"data":{"Wishlist":{"wishlistItems":` + wishlist + `}},
			"errors":[{"message":"no offer","path":["Wishlist","wishlistItems","elements",0,"offer"],"status":` + fmt.Sprint(status) + `}]}`
	})
	// An offer Epic says it does not have is no more the whole list missing
	// than one it failed to get.
	for _, status = range []int{http.StatusInternalServerError, http.StatusNotFound} {
		items, err := c.Wishlist(context.Background(), testSignIn(), WishlistParams{Offers: true})
		checkKind(t, err, ErrPartial)
		if len(items) != 2 || items[0].OfferID != "offer-1" || items[0].Offer != nil || items[1].Offer == nil || items[1].Offer.Title != "Two" {
			t.Errorf("got %+v, want both entries, the first without its offer", items)
		}
	}

	status = http.StatusInternalServerError
	for _, wishlist = range []string{"null", `{"elements":[]}`} {
		items, err := c.Wishlist(context.Background(), testSignIn(), WishlistParams{Offers: true})
		checkKind(t, err, "")
		if len(items) != 0 {
			t.Errorf("got %+v, want nothing", items)
		}
	}
}

func TestALongMessageFromTheStoreIsCutInTheErrorText(t *testing.T) {
	c, _ := store(t, func(query string, v map[string]any) (int, string) {
		return http.StatusOK, `{"errors":[{"message":"Unexpected error value: { success: false, message: \"` + strings.Repeat("WishlistQuery/wishlistItems: ", 400) +
			`com.epicgames.wishlist.notLoggedIn\" }","status":500,"correlationId":"c","stack":null}],"data":{"Wishlist":{"wishlistItems":null}}}`
	})
	_, err := c.Wishlist(context.Background(), testSignIn(), WishlistParams{})
	var e *Error
	if !errors.As(err, &e) || len(e.GraphQL) != 1 {
		t.Fatalf("err = %v, want the store's error", err)
	}
	if len(err.Error()) > 500 {
		t.Errorf("the error prints %d characters of Epic's message", len(err.Error()))
	}
	if !strings.HasSuffix(e.GraphQL[0].Message, `notLoggedIn" }`) {
		t.Errorf("the whole message is not kept in the error")
	}
}

func TestAStoreCallRefusedTheAccessTokenIsUnauthorized(t *testing.T) {
	const refused = `{"message":"WishlistQuery/wishlistItems: Request failed with status code 401","locations":[{"line":3,"column":5}],` +
		`"correlationId":"c","serviceResponse":"{\"message\":\"Something went wrong.\",` +
		`\"errorCode\":\"errors.com.epicgames.common.authentication.token_verification_failed\",\"numericErrorCode\":1031}",` +
		`"stack":null,"path":["Wishlist","wishlistItems"],"status":401}`
	tests := []struct {
		name   string
		errors string
		want   Sentinel
	}{
		{"the entry has status 401", refused, ErrUnauthorized},
		{"the statuses are mixed", refused + `,{"message":"socket hang up","path":["Wishlist"],"status":500}`, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, _ := store(t, func(query string, v map[string]any) (int, string) {
				return http.StatusOK, `{"errors":[` + tt.errors + `],"data":{"Wishlist":{"wishlistItems":null}}}`
			})
			items, err := c.Wishlist(context.Background(), testSignIn(), WishlistParams{})
			checkKind(t, err, tt.want)
			var e *Error
			if !errors.As(err, &e) || e.GraphQL[0].Status != http.StatusUnauthorized ||
				!strings.Contains(e.GraphQL[0].ServiceResponse, "token_verification_failed") {
				t.Errorf("err = %v, want Epic's entry with its status and service response", err)
			}
			if len(items) != 0 {
				t.Errorf("got %+v, want nothing", items)
			}
		})
	}
}

func TestStoreLibrary(t *testing.T) {
	c, f := store(t, func(query string, v map[string]any) (int, string) {
		record := func(i int, extra string) string {
			return fmt.Sprintf(`{"namespace":"ns%d","catalogItemId":"item%d","appName":"app%d","productId":"p","sandboxName":"Live",
				"sandboxType":"PUBLIC","recordType":"APPLICATION","acquisitionDate":"2026-01-02T15:04:05.678Z","availableDate":null,
				"dependencies":[{"namespace":"ns0","catalogItemId":"item0"}]%s}`, i, i, i, extra)
		}
		if v["cursor"] == nil {
			return http.StatusOK, `{"data":{"Library":{"libraryItems":{"records":[` +
				record(1, `,"catalogItem":{"id":"item1","namespace":"ns1","title":"The Game","description":"d","longDescription":null,
					"developer":"Dev","itemType":"DURABLE","status":"ACTIVE","entitlementName":"e","entitlementType":"EXECUTABLE",
					"creationDate":"1778615235798","lastModifiedDate":"1778615235798","eulaIds":null,"technicalDetails":null,
					"categories":[{"path":"games"}],
					"keyImages":[{"type":"DieselGameBox","url":"https://example.com/a.png","alt":"a","width":10,"height":20,"size":30,"md5":"m","uploadedDate":"1778615235798"}],
					"releaseInfo":[{"appId":"app1","platform":["Windows"],"dateAdded":null}],
					"customAttributes":[{"key":"FolderName","value":"x","type":"STRING"}],
					"mainGameItem":null,"dlcItemList":[{"id":"dlc1"}],"offers":[]},
				  "achievements":{"productId":"p","sandboxId":"ns1","totalAchievements":12,"totalProductXP":1000,"platinumRarity":{"percent":2},
					"achievementSets":[{"achievementSetId":"set","isBase":true,"totalAchievements":12,"totalXP":1000}]}`) +
				`],"responseMetadata":{"nextCursor":"c2","stateToken":"st"}}}}}`
		}
		return http.StatusOK, `{"data":{"Library":{"libraryItems":{"records":[` +
			record(2, `,"catalogItem":{"id":"item2","namespace":"ns2","title":"The DLC","categories":[{"path":"addons"}],
				"creationDate":"1778615235798","lastModifiedDate":"1778615235798","keyImages":[],"releaseInfo":[],"customAttributes":[],
				"mainGameItem":{"id":"item1"},"dlcItemList":null,"offers":[]},
			  "achievements":{"productId":null,"sandboxId":null,"totalAchievements":null,"totalProductXP":null,"platinumRarity":null,"achievementSets":[]}`) +
			`],"responseMetadata":{"nextCursor":null,"stateToken":"st"}}}}}`
	})

	records, err := c.StoreLibrary(context.Background(), testSignIn(), StoreLibraryParams{CatalogItem: true, Achievements: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 || len(f.seen()) != 2 {
		t.Fatalf("got %d records in %d requests, want 2 in 2", len(records), len(f.seen()))
	}
	if _, v := f.seen()[1].graphql(t); v["cursor"] != "c2" {
		t.Errorf("the second page was asked for with cursor %v", v["cursor"])
	}
	game := records[0]
	if game.Namespace != "ns1" || game.AppName != "app1" || game.AcquisitionDate.Year() != 2026 || !game.AvailableDate.IsZero() ||
		len(game.Dependencies) != 1 || game.Dependencies[0].CatalogItemID != "item0" {
		t.Errorf("the record decoded wrongly: %+v", game)
	}
	item := game.CatalogItem
	if item == nil || item.Title != "The Game" || item.MainGameItem != nil || len(item.DLCItemList) != 1 || item.LongDescription != "" {
		t.Fatalf("the catalog item decoded wrongly: %+v", item)
	}
	// The store gives a catalog item's times as milliseconds since 1970.
	if want := time.UnixMilli(1778615235798).UTC(); !item.CreationDate.Equal(want) || !item.KeyImages[0].UploadedDate.Equal(want) {
		t.Errorf("CreationDate = %v, want %v", item.CreationDate, want)
	}
	if !item.ReleaseInfo[0].DateAdded.IsZero() || item.KeyImages[0].Height != 20 || item.CustomAttributes[0].Type != "STRING" {
		t.Errorf("the catalog item's lists decoded wrongly: %+v", item)
	}
	if game.Achievements == nil || game.Achievements.TotalAchievements != 12 {
		t.Errorf("the achievement totals decoded wrongly: %+v", game.Achievements)
	}
	dlc := records[1]
	if dlc.CatalogItem.MainGameItem == nil || dlc.CatalogItem.MainGameItem.ID != "item1" {
		t.Errorf("a DLC is told by its main game item: %+v", dlc.CatalogItem)
	}
	if dlc.Achievements != nil {
		t.Errorf("a game without achievements must have nil totals")
	}
}

func TestStoreLibraryAsksForOnlyWhatTheCallerChose(t *testing.T) {
	c, f := store(t, func(query string, v map[string]any) (int, string) {
		return http.StatusOK, `{"data":{"Library":{"libraryItems":{"records":[],"responseMetadata":{"nextCursor":null,"stateToken":"st"}}}}}`
	})
	ctx := context.Background()
	if _, err := c.StoreLibrary(ctx, testSignIn(), StoreLibraryParams{}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.StoreLibrary(ctx, testSignIn(), StoreLibraryParams{IncludeNamespaces: []string{"ns1", `odd"one`}, CatalogItem: true}); err != nil {
		t.Fatal(err)
	}
	bare, _ := f.seen()[0].graphql(t)
	if strings.Contains(bare, "catalogItem {") || strings.Contains(bare, "achievements {") || strings.Contains(bare, "params") {
		t.Errorf("the bare list was asked for with more: %s", bare)
	}
	narrowed, _ := f.seen()[1].graphql(t)
	if !strings.Contains(narrowed, `params: { includeNs: ["ns1","odd\"one"] }`) {
		t.Errorf("the namespaces are not in the query as quoted strings: %s", narrowed)
	}
	if !strings.Contains(narrowed, "catalogItem {") || strings.Contains(narrowed, "achievements {") {
		t.Errorf("the selection is not what was chosen: %s", narrowed)
	}
}

func TestStoreLibraryGoesOnPastAPageThatCameWithErrors(t *testing.T) {
	c, f := store(t, func(query string, v map[string]any) (int, string) {
		if v["cursor"] == "c2" {
			return http.StatusOK, `{"data":{"Library":{"libraryItems":{"records":[
				{"namespace":"ns2","catalogItemId":"item2","appName":"app2","acquisitionDate":"2026-01-02T15:04:05.678Z","catalogItem":{"id":"item2","title":"Two"}}],
				"responseMetadata":{"nextCursor":null,"stateToken":"st"}}}}}`
		}
		return http.StatusOK, `{"data":{"Library":{"libraryItems":{"records":[
			{"namespace":"ns1","catalogItemId":"item1","appName":"app1","acquisitionDate":"2026-01-02T15:04:05.678Z","catalogItem":null}],
			"responseMetadata":{"nextCursor":"c2","stateToken":"st"}}}},
			"errors":[{"message":"Library/LibraryItem/catalogItem: socket hang up","path":["Library","libraryItems","records",0,"catalogItem"],"status":500}]}`
	})
	records, err := c.StoreLibrary(context.Background(), testSignIn(), StoreLibraryParams{CatalogItem: true})
	var e *Error
	if !errors.As(err, &e) || len(e.GraphQL) != 1 || !strings.Contains(e.GraphQL[0].Message, "socket hang up") {
		t.Fatalf("err = %v, want what Epic said about the failure", err)
	}
	checkKind(t, err, ErrPartial)
	if len(records) != 2 || records[0].CatalogItem != nil || records[1].CatalogItem == nil || records[1].CatalogItem.Title != "Two" {
		t.Errorf("got %d records, want both pages' records, the first without its catalog item", len(records))
	}
	if n := len(f.seen()); n != 2 {
		t.Errorf("%d requests were made, want both pages asked for", n)
	}
}

func TestAStoreLibraryPageWithErrorsIsAPartialAnswer(t *testing.T) {
	record := `{"namespace":"ns1","catalogItemId":"item1","appName":"app1","acquisitionDate":"2026-01-02T15:04:05.678Z","catalogItem":null}`
	records := record
	c, _ := store(t, func(query string, v map[string]any) (int, string) {
		return http.StatusOK, `{"data":{"Library":{"libraryItems":{"records":[` + records + `],"responseMetadata":{"nextCursor":null,"stateToken":"st"}}}},
			"errors":[{"message":"socket hang up","path":["Library","libraryItems","records",0,"catalogItem"],"status":500}]}`
	})
	page, err := c.StoreLibraryPage(context.Background(), testSignIn(), StoreLibraryParams{CatalogItem: true}, "")
	checkKind(t, err, ErrPartial)
	if len(page.Records) != 1 {
		t.Errorf("got %d records, want the one that came", len(page.Records))
	}

	records = ""
	_, err = c.StoreLibraryPage(context.Background(), testSignIn(), StoreLibraryParams{CatalogItem: true}, "")
	checkKind(t, err, "")
	_, err = c.StoreLibrary(context.Background(), testSignIn(), StoreLibraryParams{CatalogItem: true})
	checkKind(t, err, "")
}

func TestAStoreLibraryPageThatFailedWholeIsTheZeroPage(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
		want   Sentinel
	}{
		{"a status that is not 2xx", 500, `{"errors":[{"message":"Invalid request","status":500}]}`, ""},
		{"data that does not decode", 200, `{"data":{"Library":{"libraryItems":{"records":[{"namespace":"ns1"},{"namespace":2}],
			"responseMetadata":{"nextCursor":"c2","stateToken":"st"}}}}}`, ErrUnexpectedAnswer},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, _ := store(t, func(string, map[string]any) (int, string) { return tt.status, tt.body })
			page, err := c.StoreLibraryPage(context.Background(), testSignIn(), StoreLibraryParams{}, "")
			checkKind(t, err, tt.want)
			if page.Records != nil || page.NextCursor != "" || page.StateToken != "" {
				t.Errorf("got %+v, want the zero page", page)
			}
		})
	}
}

func TestAStoreLibraryCutShortHasTheKindOfWhatEndedIt(t *testing.T) {
	// The first page comes with an entry of status 404 beside it, and the
	// second is what ends the reading.
	const again = `{"data":{"Library":{"libraryItems":{"records":[
		{"namespace":"ns2","catalogItemId":"item2","appName":"app2","acquisitionDate":"2026-01-02T15:04:05.678Z"}],
		"responseMetadata":{"nextCursor":"c2","stateToken":"st"}}}}}`
	tests := []struct {
		name    string
		status  int
		body    string
		want    Sentinel
		records int
	}{
		{"a page that failed whole", 500, `{"errors":[{"message":"Invalid request","status":500}]}`, "", 1},
		{"a refused sign-in", 401, `{"errors":[{"message":"no","status":401}]}`, ErrUnauthorized, 1},
		{"a rate limit", 429, `{}`, ErrRateLimited, 1},
		{"a repeated cursor", 200, again, ErrUnexpectedAnswer, 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, _ := store(t, func(query string, v map[string]any) (int, string) {
				if v["cursor"] == "c2" {
					return tt.status, tt.body
				}
				return http.StatusOK, `{"data":{"Library":{"libraryItems":{"records":[
					{"namespace":"ns1","catalogItemId":"item1","appName":"app1","acquisitionDate":"2026-01-02T15:04:05.678Z","catalogItem":null}],
					"responseMetadata":{"nextCursor":"c2","stateToken":"st"}}}},
					"errors":[{"message":"the earlier entry","path":["Library","libraryItems","records",0,"catalogItem"],"status":404}]}`
			})
			records, err := c.StoreLibrary(context.Background(), testSignIn(), StoreLibraryParams{CatalogItem: true})
			checkKind(t, err, tt.want)
			if len(records) != tt.records {
				t.Errorf("got %d records, want %d", len(records), tt.records)
			}
			var e *Error
			if !errors.As(err, &e) || len(e.GraphQL) != 1 || e.GraphQL[0].Message != "the earlier entry" {
				t.Errorf("err = %v, want the earlier page's entry to be reached from it", err)
			}
		})
	}
}

func TestStoreLibraryStopsAtACursorItHasFollowedBefore(t *testing.T) {
	c, f := store(t, func(query string, v map[string]any) (int, string) {
		return http.StatusOK, `{"data":{"Library":{"libraryItems":{"records":[
			{"namespace":"ns1","catalogItemId":"item1","appName":"app1","acquisitionDate":"2026-01-02T15:04:05.678Z"}],
			"responseMetadata":{"nextCursor":"again","stateToken":"st"}}}}}`
	})
	records, err := c.StoreLibrary(context.Background(), testSignIn(), StoreLibraryParams{})
	if !errors.Is(err, ErrUnexpectedAnswer) {
		t.Fatalf("err = %v, want an unexpected answer", err)
	}
	if len(records) != 2 || len(f.seen()) != 2 {
		t.Errorf("got %d records from %d requests, want the reading to stop at the second page", len(records), len(f.seen()))
	}
}

func TestAnAnswerWithNeitherDataNorErrorsIsUnexpected(t *testing.T) {
	c, _ := store(t, func(query string, v map[string]any) (int, string) {
		return http.StatusOK, `{"data":null}`
	})
	_, err := c.Accounts(context.Background(), SignIn{}, []string{"account-1"})
	checkKind(t, err, ErrUnexpectedAnswer)
}

func TestAccounts(t *testing.T) {
	c, f := newFake(t, func(w http.ResponseWriter, r request) {
		if r.Path == "/account/api/public/account/displayName/Player One" {
			answer(w, http.StatusOK, `{"id":"account-1","displayName":"Player One","externalAuths":{}}`)
			return
		}
		query, v := r.graphql(t)
		if strings.Contains(query, "myAccount") {
			answer(w, http.StatusOK, `{"data":{"Account":{"myAccount":{"id":"account-1","displayName":"Player One","email":"p@example.com",
				"country":"DK","name":"Player","lastName":"One","preferredLanguage":"da","tfaEnabled":true,"emailVerified":true,
				"externalAuths":[{"type":"steam","externalAuthId":"x","externalAuthIdType":"t","accountId":"account-1",
					"externalDisplayName":"p1","authIds":[{"id":"x","type":"t"}]}]}}}}`)
			return
		}
		if strings.Contains(query, "email") || !strings.Contains(query, "{ id displayName }") {
			t.Errorf("other accounts were asked for more than their names: %s", query)
		}
		ids := v["ids"].([]any)
		if len(ids) != 2 || ids[0] != "account-1" {
			t.Errorf("ids sent: %v", ids)
		}
		answer(w, http.StatusOK, `{"data":{"Account":{"accounts":[
			{"id":"account-1","displayName":"Player One"},
			{"id":"account-2","displayName":"Other"}]}}}`)
	})
	ctx := context.Background()

	me, err := c.MyAccount(ctx, testSignIn())
	if err != nil {
		t.Fatal(err)
	}
	if me.ID != "account-1" || me.Email != "p@example.com" || me.TFAEnabled == nil || !*me.TFAEnabled ||
		len(me.ExternalAuths) != 1 || me.ExternalAuths[0].Type != "steam" || me.ExternalAuths[0].AuthIDs[0].ID != "x" {
		t.Errorf("my account decoded wrongly: %+v", me)
	}

	others, err := c.Accounts(ctx, SignIn{}, []string{"account-1", "account-2"})
	if err != nil {
		t.Fatal(err)
	}
	if len(others) != 2 || others[1] != (AccountName{ID: "account-2", DisplayName: "Other"}) {
		t.Errorf("accounts decoded wrongly: %+v", others)
	}

	found, err := c.AccountByDisplayName(ctx, testSignIn(), "Player One")
	if err != nil {
		t.Fatal(err)
	}
	if found.ID != "account-1" || found.DisplayName != "Player One" {
		t.Errorf("the lookup decoded wrongly: %+v", found)
	}
	last := f.seen()[2]
	if last.Method != http.MethodGet || last.Header.Get("Authorization") != "bearer access-1" {
		t.Errorf("the lookup was %s with Authorization %q", last.Method, last.Header.Get("Authorization"))
	}
}

func TestCountTokens(t *testing.T) {
	tests := []struct {
		query string
		want  int
	}{
		{"", 0},
		{"query { Account { myAccount { id } } }", 10},
		{"query ($l: String!, $s0: String!) { Achievement { n0: productAchievementsRecordBySandbox(sandboxId: $s0, locale: $l) { productId } } }", 34},
		{"{ a { __typename ... on B { c } } }", 12},
		{`{ a(params: { includeNs: [x, y] }) { b } }`, 18},
	}
	for _, tt := range tests {
		if got := countTokens(tt.query); got != tt.want {
			t.Errorf("countTokens(%q) = %d, want %d", tt.query, got, tt.want)
		}
	}
}
