package epicgames

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestLauncherAssets(t *testing.T) {
	c, f := newFake(t, func(w http.ResponseWriter, r request) {
		answer(w, http.StatusOK, `[
			{"appName":"app1","namespace":"ns1","catalogItemId":"item1","buildVersion":"1.0","assetId":"asset1","labelName":"Live-Windows",
			 "metadata":{"installationPoolId":"pool","update_type":"x","hasDependencyConfig":true},"sidecarRvn":4,"sdMetaHash":"h","somethingNew":1},
			{"appName":"app2","namespace":"ns2","catalogItemId":"item2","buildVersion":"2.0","assetId":"asset2","labelName":"Live-Windows"}
		]`)
	})
	assets, err := c.LauncherAssets(context.Background(), testSignIn(), "Windows")
	if err != nil {
		t.Fatal(err)
	}
	r := f.seen()[0]
	if r.Path != "/launcher/api/public/assets/Windows" || r.Query.Get("label") != "Live" {
		t.Errorf("asked for %s?%s", r.Path, r.Query.Encode())
	}
	if r.Header.Get("Authorization") != "bearer access-1" {
		t.Errorf("Authorization = %q", r.Header.Get("Authorization"))
	}
	if len(assets) != 2 {
		t.Fatalf("got %d assets", len(assets))
	}
	a := assets[0]
	if a.AppName != "app1" || a.Namespace != "ns1" || a.CatalogItemID != "item1" || a.BuildVersion != "1.0" || a.AssetID != "asset1" {
		t.Errorf("the first asset decoded wrongly: %+v", a)
	}
	if a.Metadata == nil || a.Metadata.InstallationPoolID != "pool" || a.Metadata.HasDependencyConfig == nil || !*a.Metadata.HasDependencyConfig {
		t.Errorf("the metadata decoded wrongly: %+v", a.Metadata)
	}
	if a.SidecarRvn == nil || *a.SidecarRvn != 4 || a.SdMetaHash != "h" {
		t.Errorf("the fields some assets have decoded wrongly: %+v", a)
	}
	if !strings.Contains(string(a.Raw), `"somethingNew":1`) {
		t.Errorf("Raw does not hold a field the client has no name for: %s", a.Raw)
	}
	if assets[1].Metadata != nil || assets[1].SidecarRvn != nil {
		t.Errorf("an asset without metadata got some: %+v", assets[1])
	}
}

// libraryPages answers the library service's items call with three pages.
func libraryPages(w http.ResponseWriter, r request) {
	record := func(i int) string {
		return fmt.Sprintf(`{"namespace":"ns%d","catalogItemId":"item%d","appName":"app%d","productId":"p","sandboxName":"Live",
			"sandboxType":"PUBLIC","recordType":"APPLICATION","acquisitionDate":"2026-01-02T15:04:05.678Z","dependencies":[],
			"country":"DK","platform":["Windows","Mac"]}`, i, i, i)
	}
	switch r.Query.Get("cursor") {
	case "":
		answer(w, http.StatusOK, `{"records":[`+record(1)+`,`+record(2)+`],"responseMetadata":{"nextCursor":"c2","stateToken":"st"}}`)
	case "c2":
		answer(w, http.StatusOK, `{"records":[`+record(3)+`],"responseMetadata":{"nextCursor":"c3","stateToken":"st"}}`)
	case "c3":
		answer(w, http.StatusOK, `{"records":[`+strings.Replace(record(4), `"dependencies"`, `"availableDate":"2026-02-02T15:04:05.678Z","dependencies"`, 1)+
			`],"responseMetadata":{"stateToken":"st"}}`)
	default:
		answer(w, http.StatusBadRequest, `{}`)
	}
}

func TestLibraryFollowsTheCursorToTheLastPage(t *testing.T) {
	c, f := newFake(t, libraryPages)

	records, err := c.Library(context.Background(), testSignIn(), LibraryParams{})
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 4 {
		t.Fatalf("got %d records, want the 4 of three pages", len(records))
	}
	seen := f.seen()
	if len(seen) != 3 {
		t.Fatalf("%d requests were made, want 3", len(seen))
	}
	for i, r := range seen {
		if r.Path != "/library/api/public/items" {
			t.Errorf("request %d asked for %s", i, r.Path)
		}
		if r.Query.Get("includeMetadata") != "true" {
			t.Errorf("request %d was sent without includeMetadata=true, so the answer has no cursor", i)
		}
	}
	first := records[0]
	if first.Namespace != "ns1" || first.CatalogItemID != "item1" || first.AppName != "app1" || first.SandboxType != "PUBLIC" ||
		first.RecordType != "APPLICATION" || first.Country != "DK" || len(first.Platform) != 2 {
		t.Errorf("the first record decoded wrongly: %+v", first)
	}
	if want := time.Date(2026, 1, 2, 15, 4, 5, 678e6, time.UTC); !first.AcquisitionDate.Equal(want) {
		t.Errorf("AcquisitionDate = %v, want %v", first.AcquisitionDate, want)
	}
	if first.AvailableDate != nil {
		t.Errorf("a record without availableDate got one")
	}
	if records[3].AvailableDate == nil || records[3].AvailableDate.Month() != time.February {
		t.Errorf("availableDate decoded wrongly: %v", records[3].AvailableDate)
	}
	if !json.Valid(first.Raw) || !strings.Contains(string(first.Raw), `"sandboxName":"Live"`) {
		t.Errorf("Raw is not the record Epic sent: %s", first.Raw)
	}
}

func TestLibraryStopsAtACursorItHasFollowedBefore(t *testing.T) {
	c, f := newFake(t, func(w http.ResponseWriter, r request) {
		answer(w, http.StatusOK, `{"records":[{"namespace":"ns","catalogItemId":"item","appName":"app",
			"acquisitionDate":"2026-01-02T15:04:05.678Z"}],"responseMetadata":{"nextCursor":"again","stateToken":"st"}}`)
	})
	records, err := c.Library(context.Background(), testSignIn(), LibraryParams{})
	if !errors.Is(err, ErrUnexpectedAnswer) {
		t.Fatalf("err = %v, want an unexpected answer", err)
	}
	if len(records) != 2 || len(f.seen()) != 2 {
		t.Errorf("got %d records from %d requests, want the reading to stop at the second page", len(records), len(f.seen()))
	}
}

func TestLibraryParamsGoInTheAddress(t *testing.T) {
	c, f := newFake(t, libraryPages)
	_, err := c.LibraryPage(context.Background(), testSignIn(),
		LibraryParams{IncludeNamespace: "in", ExcludeNamespace: "out", Platform: "Mac", Limit: 20}, "")
	if err != nil {
		t.Fatal(err)
	}
	q := f.seen()[0].Query
	for key, want := range map[string]string{"includeNs": "in", "excludeNs": "out", "platform": "Mac", "limit": "20", "includeMetadata": "true"} {
		if got := q.Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	if q.Has("cursor") {
		t.Errorf("the first page was asked for with a cursor")
	}
}

func TestLibraryKeepsWhatItFetchedWhenAPageFails(t *testing.T) {
	c, _ := newFake(t, func(w http.ResponseWriter, r request) {
		if r.Query.Get("cursor") == "c2" {
			epicError(w, http.StatusInternalServerError, "errors.com.epicgames.common.server_error", 1000, "Sorry")
			return
		}
		libraryPages(w, r)
	})
	records, err := c.Library(context.Background(), testSignIn(), LibraryParams{})
	if err == nil {
		t.Fatal("no error, though the second page failed")
	}
	if len(records) != 2 {
		t.Errorf("got %d records with the error, want the first page's 2", len(records))
	}
}

func TestLibraryOfAnAccountThatOwnsNothing(t *testing.T) {
	c, _ := newFake(t, func(w http.ResponseWriter, r request) {
		answer(w, http.StatusOK, `{"records":[],"responseMetadata":{"stateToken":"st"}}`)
	})
	records, err := c.Library(context.Background(), testSignIn(), LibraryParams{})
	if err != nil || len(records) != 0 {
		t.Errorf("records = %v, err = %v", records, err)
	}
}

func TestEntitlementsReadsUntilAShortPage(t *testing.T) {
	const total = 1003
	c, f := newFake(t, func(w http.ResponseWriter, r request) {
		start, _ := strconv.Atoi(r.Query.Get("start"))
		count, _ := strconv.Atoi(r.Query.Get("count"))
		var list []string
		for i := start; i < min(start+count, total); i++ {
			list = append(list, fmt.Sprintf(`{"id":"e%d","entitlementName":"name","namespace":"ns","catalogItemId":"item",
				"accountId":"account-1","identityId":"account-1","entitlementType":"AUDIENCE","grantDate":"2026-01-02T15:04:05.678Z",
				"consumable":false,"status":"ACTIVE","active":true,"useCount":0,"originalUseCount":0,"platformType":"EPIC",
				"created":"2026-01-02T15:04:05.678Z","updated":"2026-01-02T15:04:05.678Z","groupEntitlement":false,
				"readFromCache":true,"country":"DK","store":"EGS"}`, i))
		}
		answer(w, http.StatusOK, "["+strings.Join(list, ",")+"]")
	})

	ents, err := c.Entitlements(context.Background(), testSignIn())
	if err != nil {
		t.Fatal(err)
	}
	if len(ents) != total {
		t.Fatalf("got %d entitlements, want %d", len(ents), total)
	}
	seen := f.seen()
	if len(seen) != 2 {
		t.Fatalf("%d requests were made, want 2", len(seen))
	}
	if seen[0].Path != "/entitlement/api/account/account-1/entitlements" {
		t.Errorf("asked for %s", seen[0].Path)
	}
	if seen[0].Query.Get("start") != "0" || seen[1].Query.Get("start") != "1000" || seen[1].Query.Get("count") != "1000" {
		t.Errorf("pages were asked for with %s and %s", seen[0].Query.Encode(), seen[1].Query.Encode())
	}
	e := ents[1002]
	if e.ID != "e1002" || e.EntitlementType != "AUDIENCE" || !e.Active || !e.ReadFromCache || e.Store != "EGS" || e.GrantDate.Year() != 2026 {
		t.Errorf("the last entitlement decoded wrongly: %+v", e)
	}
}

func TestPlaytime(t *testing.T) {
	c, f := newFake(t, func(w http.ResponseWriter, r request) {
		answer(w, http.StatusOK, `[{"accountId":"account-1","artifactId":"app1","totalTime":462}]`)
	})
	played, err := c.Playtime(context.Background(), testSignIn())
	if err != nil {
		t.Fatal(err)
	}
	if got := f.seen()[0].Path; got != "/library/api/public/playtime/account/account-1/all" {
		t.Errorf("asked for %s", got)
	}
	if len(played) != 1 || played[0].ArtifactID != "app1" || played[0].TotalTime != 462 {
		t.Fatalf("played = %+v", played)
	}
	if got := played[0].Duration(); got != 7*time.Minute+42*time.Second {
		t.Errorf("Duration = %v: totalTime is in seconds", got)
	}
}

func TestSomebodyElsesPlaytimeIsForbidden(t *testing.T) {
	c, _ := newFake(t, func(w http.ResponseWriter, r request) {
		answer(w, http.StatusForbidden, `{"errorCode":"errors.com.epicgames.common.missing_permission",
			"errorMessage":"Sorry your login does not posses the permissions 'x' needed to perform the requested operation",
			"messageVars":["x","READ"],"numericErrorCode":1023,"originatingService":"library","intent":"prod"}`)
	})
	_, err := c.Playtime(context.Background(), testSignIn())
	if !errors.Is(err, ErrForbidden) {
		t.Fatalf("err = %v, want forbidden", err)
	}
	var e *Error
	if !errors.As(err, &e) || e.NumericCode != 1023 || len(e.MessageVars) != 2 || e.MessageVars[0] != "x" {
		t.Errorf("the error does not carry Epic's document: %+v", e)
	}
}
