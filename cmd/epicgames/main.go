// Command epicgames exercises the go-epicgames client from a terminal: it
// signs in, keeps the sign-in in a file, and prints what Epic answers as
// JSON.
//
//	go run github.com/drzero42/go-epicgames/cmd/epicgames@latest login
//	go run github.com/drzero42/go-epicgames/cmd/epicgames@latest library
//
// Run it without arguments for the list of commands.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	epicgames "github.com/drzero42/go-epicgames"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	a := &app{
		stdin:  os.Stdin,
		stdout: os.Stdout,
		stderr: os.Stderr,
		http:   &http.Client{Timeout: time.Minute},
	}
	code := a.run(ctx, os.Args[1:])
	stop()
	os.Exit(code)
}

// app is one run of the program.
type app struct {
	stdin  io.Reader
	stdout io.Writer
	stderr io.Writer
	http   *http.Client
	// options are passed to the client; tests point it at a fake Epic.
	options []epicgames.Option

	// signInPath is the file the sign-in is kept in.
	signInPath string
	// anonymous asks without a sign-in.
	anonymous bool
}

// command is one thing the program can do.
type command struct {
	name    string
	args    string
	summary string
	run     func(ctx context.Context, a *app, c *epicgames.Client, args []string) error
}

func commands() []command {
	return []command{
		{"login", "", "sign in with an authorization code and keep the sign-in", login},
		{"whoami", "", "check the sign-in and say whose it is", whoami},
		{"renew", "", "renew the sign-in now", renew},
		{"library", "[-platform P] [-namespace NS]", "what the account owns, from the library service", library},
		{"store-library", "[-catalog] [-achievements] [NAMESPACE...]", "what the account owns, from the store", storeLibrary},
		{"assets", "PLATFORM", "what the account can install on a platform", assets},
		{"entitlements", "", "the account's entitlements", entitlements},
		{"playtime", "", "how long the account has played each game", playtime},
		{"catalog", "[-country C] [-locale L] [-main-game] [-dlc] NAMESPACE ID...", "catalog items of a namespace", catalog},
		{"offers", "[-country C] [-locale L] NAMESPACE", "what the store sells in a namespace", offers},
		{"prices", "-country C NAMESPACE/OFFER...", "what offers cost now", prices},
		{"store-offers", "[-country C] NAMESPACE/OFFER...", "offers as the store gives them", storeOffers},
		{"search", "[-country C] [-locale L] [-details] [-max N] [-count N] [-start N] [FILTER...] [KEYWORD...]", "search the store; -h lists the filters", search},
		{"achievements", "[-locale L] [-totals] [-all | NAMESPACE...]", "games' achievements", achievements},
		{"progress", "[-totals] [-all | NAMESPACE...]", "the player's progress in games' achievements", progress},
		{"profile", "ACCOUNT", "a player's store profile", profile},
		{"profile-achievements", "[-totals] ACCOUNT PRODUCT", "any player's progress in one game", profileAchievements},
		{"wishlist", "[-offers] [-country C]", "the player's wishlist", wishlist},
		{"account", "", "what the store says about the signed-in account", account},
		{"accounts", "ACCOUNT...", "the display names of accounts", accounts},
		{"lookup", "DISPLAYNAME", "the account behind a display name", lookup},
	}
}

func (a *app) usage() {
	fmt.Fprint(a.stderr, `epicgames reads what Epic Games holds about an account and its store.

Usage: epicgames [-signin FILE] [-anonymous] COMMAND [ARGUMENTS]

  -signin FILE   the file the sign-in is kept in (default: `+displayPath(defaultSignInPath())+`,
                 or $EPICGAMES_SIGNIN). It is a secret: whoever has it reads the account.
  -anonymous     ask without a sign-in. Epic answers achievements, prices, searches,
                 profiles and accounts that way.

Commands:
`)
	for _, c := range commands() {
		fmt.Fprintf(a.stderr, "  %-21s %s\n", c.name, c.summary)
		if c.args != "" {
			fmt.Fprintf(a.stderr, "  %-21s   %s %s\n", "", c.name, c.args)
		}
	}
	fmt.Fprint(a.stderr, "\nAnswers are printed as JSON. A NAMESPACE/OFFER is an offer's namespace and id, as `offers` prints them.\n")
}

// run does what args say and returns the exit code.
func (a *app) run(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("epicgames", flag.ContinueOnError)
	fs.SetOutput(a.stderr)
	fs.Usage = a.usage
	path := os.Getenv("EPICGAMES_SIGNIN")
	if path == "" {
		path = defaultSignInPath()
	}
	fs.StringVar(&a.signInPath, "signin", path, "")
	fs.BoolVar(&a.anonymous, "anonymous", false, "")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() == 0 {
		a.usage()
		return 2
	}
	name, rest := fs.Arg(0), fs.Args()[1:]
	for _, cmd := range commands() {
		if cmd.name != name {
			continue
		}
		client, err := epicgames.New(a.http, a.options...)
		if err == nil {
			err = cmd.run(ctx, a, client, rest)
		}
		switch {
		case err == nil:
			return 0
		case errors.Is(err, flag.ErrHelp):
			return 0
		case errors.Is(err, errUsage):
			fmt.Fprintf(a.stderr, "usage: epicgames %s %s\n", cmd.name, cmd.args)
			return 2
		}
		fmt.Fprintln(a.stderr, explain(err))
		return 1
	}
	fmt.Fprintf(a.stderr, "epicgames: no command %q\n\n", name)
	a.usage()
	return 2
}

// errUsage says a command was given the wrong arguments.
var errUsage = errors.New("wrong arguments")

// explain says what an error means for the person at the terminal.
func explain(err error) string {
	hint := ""
	switch {
	case errors.Is(err, epicgames.ErrSignInAgain):
		hint = "The stored sign-in no longer works. Run `epicgames login`."
	case errors.Is(err, epicgames.ErrCodeRefused):
		hint = "Epic does not know that code. A code works once and for a short time: get a new one."
	case errors.Is(err, epicgames.ErrCorrectiveAction):
		hint = "Epic wants you to accept something first. Sign in on epicgames.com in a browser, then try again."
	case errors.Is(err, epicgames.ErrUnauthorized):
		hint = "Epic did not accept the sign-in, or this needs one and got none. Run `epicgames renew`, or `epicgames login`."
	case errors.Is(err, epicgames.ErrRateLimited):
		hint = "Epic is limiting requests. Try again later."
	case errors.Is(err, errNoSignIn):
		hint = "Run `epicgames login` first, or use -anonymous for what Epic answers without a sign-in."
	}
	if hint == "" {
		return err.Error()
	}
	return err.Error() + "\n" + hint
}

// flags makes the flag set of a command.
func (a *app) flags(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(a.stderr)
	return fs
}

// print writes v as JSON.
func (a *app) print(v any) error {
	enc := json.NewEncoder(a.stdout)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}

// printWith prints what a call returned, also when it failed part-way: the
// client returns what it fetched together with the error.
func (a *app) printWith(v any, n int, err error) error {
	if err != nil && n == 0 {
		return err
	}
	if perr := a.print(v); perr != nil {
		return perr
	}
	return err
}

// Signing in.

func login(ctx context.Context, a *app, c *epicgames.Client, args []string) error {
	if len(args) != 0 {
		return errUsage
	}
	fmt.Fprintf(a.stderr, `Open this address in a browser where you are signed in to Epic:

  %s

Not signed in there? Open this one, sign in, and you are sent on to the first:

  %s

The page shows a short JSON document. Paste it, or just its authorizationCode, here:
`, c.AuthorizationCodeURL(), c.LoginURL())
	line, err := bufio.NewReader(a.stdin).ReadString('\n')
	if err != nil && (err != io.EOF || strings.TrimSpace(line) == "") {
		return fmt.Errorf("reading the code: %w", err)
	}
	code, err := codeFrom(line)
	if err != nil {
		return err
	}
	s, err := c.SignIn(ctx, code)
	if err != nil {
		return err
	}
	if err := saveSignIn(a.signInPath, s); err != nil {
		return err
	}
	fmt.Fprintf(a.stderr, "Signed in as %s. The sign-in is in %s: keep it to yourself.\n", s.DisplayName, a.signInPath)
	return nil
}

// codeFrom takes the authorization code out of what was pasted: the code
// itself, or the JSON document Epic shows it in.
func codeFrom(pasted string) (string, error) {
	pasted = strings.TrimSpace(pasted)
	if strings.HasPrefix(pasted, "{") {
		var doc struct {
			AuthorizationCode string `json:"authorizationCode"`
		}
		if err := json.Unmarshal([]byte(pasted), &doc); err != nil {
			return "", fmt.Errorf("that is not the JSON document Epic shows: %w", err)
		}
		pasted = doc.AuthorizationCode
	}
	pasted = strings.Trim(pasted, `"`)
	if pasted == "" {
		return "", errors.New("no authorization code was given")
	}
	return pasted, nil
}

func whoami(ctx context.Context, a *app, c *epicgames.Client, args []string) error {
	if len(args) != 0 {
		return errUsage
	}
	s, err := a.signIn(ctx, c)
	if err != nil {
		return err
	}
	v, err := c.Verify(ctx, s)
	if err != nil {
		return err
	}
	return a.print(struct {
		DisplayName      string    `json:"displayName"`
		AccountID        string    `json:"accountId"`
		AccessUntil      time.Time `json:"accessUntil"`
		EpicSaysUntil    time.Time `json:"epicSaysAccessUntil"`
		RenewableUntil   time.Time `json:"renewableUntil"`
		SignInKeptInFile string    `json:"signInFile"`
	}{v.DisplayName, v.AccountID, s.ExpiresAt.Local(), v.ExpiresAt.Local(), s.RefreshExpiresAt.Local(), a.signInPath})
}

func renew(ctx context.Context, a *app, c *epicgames.Client, args []string) error {
	if len(args) != 0 {
		return errUsage
	}
	old, err := loadSignIn(a.signInPath)
	if err != nil {
		return err
	}
	s, err := c.Renew(ctx, old)
	if err != nil {
		return err
	}
	if err := saveSignIn(a.signInPath, s); err != nil {
		return err
	}
	fmt.Fprintf(a.stderr, "Renewed the sign-in of %s. Access until %s.\n", s.DisplayName, s.ExpiresAt.Local().Format(time.RFC1123))
	return nil
}

// signIn returns the sign-in to ask with: none when -anonymous was given,
// otherwise the stored one, renewed and stored again first when it is about
// to run out.
func (a *app) signIn(ctx context.Context, c *epicgames.Client) (epicgames.SignIn, error) {
	if a.anonymous {
		return epicgames.SignIn{}, nil
	}
	s, err := loadSignIn(a.signInPath)
	if err != nil {
		return epicgames.SignIn{}, err
	}
	fresh, renewed, err := c.Fresh(ctx, s)
	if err != nil {
		return epicgames.SignIn{}, err
	}
	if renewed {
		// Stored before it is used, so the newest sign-in is the one kept.
		if err := saveSignIn(a.signInPath, fresh); err != nil {
			return epicgames.SignIn{}, err
		}
	}
	return fresh, nil
}

// What an account owns.

func library(ctx context.Context, a *app, c *epicgames.Client, args []string) error {
	fs := a.flags("library")
	var p epicgames.LibraryParams
	fs.StringVar(&p.Platform, "platform", "", "only records for this platform, such as Windows or Mac")
	fs.StringVar(&p.IncludeNamespace, "namespace", "", "only this namespace's records")
	fs.StringVar(&p.ExcludeNamespace, "not-namespace", "", "every record but this namespace's")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errUsage
	}
	s, err := a.signIn(ctx, c)
	if err != nil {
		return err
	}
	records, err := c.Library(ctx, s, p)
	return a.printWith(records, len(records), err)
}

func storeLibrary(ctx context.Context, a *app, c *epicgames.Client, args []string) error {
	fs := a.flags("store-library")
	var p epicgames.StoreLibraryParams
	fs.BoolVar(&p.CatalogItem, "catalog", false, "with each record's catalog item")
	fs.BoolVar(&p.Achievements, "achievements", false, "with each record's achievement totals")
	if err := fs.Parse(args); err != nil {
		return err
	}
	p.IncludeNamespaces = fs.Args()
	s, err := a.signIn(ctx, c)
	if err != nil {
		return err
	}
	records, err := c.StoreLibrary(ctx, s, p)
	return a.printWith(records, len(records), err)
}

func assets(ctx context.Context, a *app, c *epicgames.Client, args []string) error {
	if len(args) != 1 {
		return errUsage
	}
	s, err := a.signIn(ctx, c)
	if err != nil {
		return err
	}
	list, err := c.LauncherAssets(ctx, s, args[0])
	return a.printWith(list, len(list), err)
}

func entitlements(ctx context.Context, a *app, c *epicgames.Client, args []string) error {
	if len(args) != 0 {
		return errUsage
	}
	s, err := a.signIn(ctx, c)
	if err != nil {
		return err
	}
	list, err := c.Entitlements(ctx, s)
	return a.printWith(list, len(list), err)
}

func playtime(ctx context.Context, a *app, c *epicgames.Client, args []string) error {
	if len(args) != 0 {
		return errUsage
	}
	s, err := a.signIn(ctx, c)
	if err != nil {
		return err
	}
	list, err := c.Playtime(ctx, s)
	return a.printWith(list, len(list), err)
}

// The catalog and the store.

func catalog(ctx context.Context, a *app, c *epicgames.Client, args []string) error {
	fs := a.flags("catalog")
	var p epicgames.CatalogParams
	fs.StringVar(&p.Country, "country", "", "the country, such as DK")
	fs.StringVar(&p.Locale, "locale", "", "the language of the texts, such as en")
	fs.BoolVar(&p.MainGameDetails, "main-game", false, "with each DLC's game, which is what tells a DLC from a game")
	fs.BoolVar(&p.DLCDetails, "dlc", false, "with each game's list of DLC, which makes the answer much larger")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() < 2 {
		return errUsage
	}
	s, err := a.signIn(ctx, c)
	if err != nil {
		return err
	}
	items, err := c.CatalogItems(ctx, s, fs.Arg(0), fs.Args()[1:], p)
	return a.printWith(items, len(items), err)
}

func offers(ctx context.Context, a *app, c *epicgames.Client, args []string) error {
	fs := a.flags("offers")
	var p epicgames.OfferParams
	fs.StringVar(&p.Country, "country", "", "the country whose currency the prices come in, such as DK")
	fs.StringVar(&p.Locale, "locale", "", "the language of the texts, such as en")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errUsage
	}
	s, err := a.signIn(ctx, c)
	if err != nil {
		return err
	}
	list, err := c.Offers(ctx, s, fs.Arg(0), p)
	return a.printWith(list, len(list), err)
}

func prices(ctx context.Context, a *app, c *epicgames.Client, args []string) error {
	fs := a.flags("prices")
	country := fs.String("country", "", "the country, such as DK (required)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	refs, err := offerRefs(fs.Args())
	if err != nil || *country == "" || len(refs) == 0 {
		return errUsage
	}
	s, err := a.signIn(ctx, c)
	if err != nil {
		return err
	}
	answered, err := c.StorePrices(ctx, s, *country, refs)
	return a.printWith(inOrder(refs, answered), len(answered), err)
}

func storeOffers(ctx context.Context, a *app, c *epicgames.Client, args []string) error {
	fs := a.flags("store-offers")
	country := fs.String("country", "", "the country to give prices for, such as DK; without it there are no prices")
	if err := fs.Parse(args); err != nil {
		return err
	}
	refs, err := offerRefs(fs.Args())
	if err != nil || len(refs) == 0 {
		return errUsage
	}
	s, err := a.signIn(ctx, c)
	if err != nil {
		return err
	}
	answered, err := c.StoreOffers(ctx, s, *country, refs)
	return a.printWith(inOrder(refs, answered), len(answered), err)
}

func search(ctx context.Context, a *app, c *epicgames.Client, args []string) error {
	fs := a.flags("search")
	var p epicgames.StoreSearchParams
	fs.StringVar(&p.Country, "country", "", "the country to give prices for, such as DK; without it there are no prices")
	fs.StringVar(&p.Locale, "locale", "", "the language of the texts, such as en")
	fs.BoolVar(&p.Details, "details", false, "give every field of each offer")
	fs.IntVar(&p.Count, "count", 0, "how many offers a page asks for")
	most := fs.Int("max", 200, "read this many offers at most; every 40 cost a request")
	start := fs.Int("start", -1, "read one page only, beginning with this offer, counted from 0")
	fs.StringVar(&p.Namespace, "namespace", "", "only a namespace's offers")
	fs.StringVar(&p.ItemNamespace, "item-namespace", "", "only offers that grant an item of this namespace")
	fs.StringVar(&p.Category, "category", "", "only offers in a category, such as games/edition/base")
	fs.StringVar(&p.OfferType, "type", "", "only offers of a type, such as BASE_GAME")
	fs.StringVar(&p.Tag, "tag", "", "only offers with a tag, by its id")
	fs.StringVar(&p.SupportedPlatform, "platform", "", "only offers for a platform, such as Windows")
	fs.StringVar(&p.Status, "status", "", "only offers with a status, such as SUNSET")
	fs.StringVar(&p.AllowCountries, "allow-countries", "", "only offers that may be sold in these countries, such as DK,US")
	optionalBool(fs, &p.OnSale, "on-sale", "only offers on sale, or with =false only the others")
	optionalBool(fs, &p.FreeGame, "free", "only free games, or with =false only the others")
	optionalBool(fs, &p.ComingSoon, "coming-soon", "only offers not yet released, or with =false only the others")
	fs.StringVar(&p.EffectiveDate, "effective-date", "", "only offers with this date in a range, such as [2026-01-01,2026-02-01]")
	fs.StringVar(&p.ReleaseDate, "release-date", "", "only offers released in a range, such as [2026-01-01,]")
	fs.StringVar(&p.PriceRange, "price-range", "", "only offers with a price in a range, such as [0,1000]")
	fs.StringVar(&p.SortBy, "sort-by", "", "the order, such as relevancy, title or releaseDate")
	fs.StringVar(&p.SortDir, "sort-dir", "", "ASC or DESC")
	if err := fs.Parse(args); err != nil {
		return err
	}
	p.Keywords = strings.Join(fs.Args(), " ")
	if p.Keywords == "" && fs.NFlag() == 0 || *most <= 0 {
		return errUsage
	}
	s, err := a.signIn(ctx, c)
	if err != nil {
		return err
	}
	if *start >= 0 {
		page, err := c.StoreSearchPage(ctx, s, p, *start)
		return a.printWith(page, len(page.Offers), err)
	}
	offers, err := c.StoreSearch(ctx, s, p, *most)
	if offers == nil {
		offers = []epicgames.StoreOffer{} // A search that finds nothing prints an empty list.
	}
	return a.printWith(offers, len(offers), err)
}

// optionalBool defines a flag that sets p to what it is given, and leaves it
// nil when it is not.
func optionalBool(fs *flag.FlagSet, p **bool, name, usage string) {
	fs.BoolFunc(name, usage, func(text string) error {
		v, err := strconv.ParseBool(text)
		if err != nil {
			return err
		}
		*p = &v
		return nil
	})
}

// askedOffer is an offer that was asked for and what Epic answered: null
// when Epic has no such offer.
type askedOffer struct {
	Namespace string                `json:"namespace"`
	ID        string                `json:"id"`
	Offer     *epicgames.StoreOffer `json:"offer"`
}

// inOrder lists the offers Epic answered for in the order they were asked
// for. An offer Epic failed for is left out; the error says why.
func inOrder(refs []epicgames.OfferRef, answered map[epicgames.OfferRef]*epicgames.StoreOffer) []askedOffer {
	list := make([]askedOffer, 0, len(answered))
	for _, ref := range refs {
		if offer, ok := answered[ref]; ok {
			list = append(list, askedOffer{Namespace: ref.Namespace, ID: ref.ID, Offer: offer})
		}
	}
	return list
}

// offerRefs reads offers written as NAMESPACE/OFFER.
func offerRefs(args []string) ([]epicgames.OfferRef, error) {
	refs := make([]epicgames.OfferRef, len(args))
	for i, arg := range args {
		ns, id, ok := strings.Cut(arg, "/")
		if !ok || ns == "" || id == "" {
			return nil, fmt.Errorf("%q is not NAMESPACE/OFFER", arg)
		}
		refs[i] = epicgames.OfferRef{Namespace: ns, ID: id}
	}
	return refs, nil
}

// Achievements.

func achievements(ctx context.Context, a *app, c *epicgames.Client, args []string) error {
	fs := a.flags("achievements")
	locale := fs.String("locale", "en", "the language of the texts")
	totals := fs.Bool("totals", false, "only the counts and sets, not every achievement")
	all := fs.Bool("all", false, "for every namespace in the library")
	if err := fs.Parse(args); err != nil {
		return err
	}
	s, namespaces, err := a.namespaces(ctx, c, fs.Args(), *all)
	if err != nil {
		return err
	}
	var games map[string]*epicgames.GameAchievements
	if *totals {
		games, err = c.AchievementTotals(ctx, s, namespaces)
	} else {
		games, err = c.Achievements(ctx, s, *locale, namespaces)
	}
	return a.printWith(games, len(games), err)
}

func progress(ctx context.Context, a *app, c *epicgames.Client, args []string) error {
	fs := a.flags("progress")
	totals := fs.Bool("totals", false, "only the counts, not every achievement unlocked")
	all := fs.Bool("all", false, "for every namespace in the library")
	if err := fs.Parse(args); err != nil {
		return err
	}
	s, namespaces, err := a.namespaces(ctx, c, fs.Args(), *all)
	if err != nil {
		return err
	}
	var records map[string][]epicgames.PlayerRecord
	if *totals {
		records, err = c.PlayerAchievementTotals(ctx, s, namespaces)
	} else {
		records, err = c.PlayerAchievements(ctx, s, namespaces)
	}
	return a.printWith(records, len(records), err)
}

// namespaces returns the sign-in and the namespaces a command is about: the
// ones given, or with all every namespace in the library, which needs the
// stored sign-in even when the question itself does not.
func (a *app) namespaces(ctx context.Context, c *epicgames.Client, given []string, all bool) (epicgames.SignIn, []string, error) {
	if all == (len(given) > 0) {
		return epicgames.SignIn{}, nil, errUsage
	}
	s, err := a.signIn(ctx, c)
	if err != nil || !all {
		return s, given, err
	}
	records, err := c.Library(ctx, s, epicgames.LibraryParams{})
	if err != nil {
		return s, nil, err
	}
	seen := map[string]bool{}
	var namespaces []string
	for _, r := range records {
		if !seen[r.Namespace] {
			seen[r.Namespace] = true
			namespaces = append(namespaces, r.Namespace)
		}
	}
	return s, namespaces, nil
}

func profile(ctx context.Context, a *app, c *epicgames.Client, args []string) error {
	if len(args) != 1 {
		return errUsage
	}
	s, err := a.signIn(ctx, c)
	if err != nil {
		return err
	}
	p, err := c.Profile(ctx, s, args[0])
	if err != nil && !errors.Is(err, epicgames.ErrPartial) {
		return err
	}
	return a.printWith(p, 1, err)
}

func profileAchievements(ctx context.Context, a *app, c *epicgames.Client, args []string) error {
	fs := a.flags("profile-achievements")
	totals := fs.Bool("totals", false, "leave out the achievements themselves")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 2 {
		return errUsage
	}
	s, err := a.signIn(ctx, c)
	if err != nil {
		return err
	}
	read := c.ProfileAchievements
	if *totals {
		read = c.ProfileAchievementTotals
	}
	p, err := read(ctx, s, fs.Arg(0), fs.Arg(1))
	if err != nil {
		return err
	}
	return a.print(p)
}

// The player.

func wishlist(ctx context.Context, a *app, c *epicgames.Client, args []string) error {
	fs := a.flags("wishlist")
	withOffers := fs.Bool("offers", false, "give each entry's offer")
	country := fs.String("country", "", "the country to give prices for, such as DK; without it there are no prices")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errUsage
	}
	s, err := a.signIn(ctx, c)
	if err != nil {
		return err
	}
	items, err := c.Wishlist(ctx, s, epicgames.WishlistParams{Offers: *withOffers, Country: *country})
	return a.printWith(items, len(items), err)
}

func account(ctx context.Context, a *app, c *epicgames.Client, args []string) error {
	if len(args) != 0 {
		return errUsage
	}
	s, err := a.signIn(ctx, c)
	if err != nil {
		return err
	}
	acc, err := c.MyAccount(ctx, s)
	if err != nil {
		return err
	}
	return a.print(acc)
}

func accounts(ctx context.Context, a *app, c *epicgames.Client, args []string) error {
	if len(args) == 0 {
		return errUsage
	}
	s, err := a.signIn(ctx, c)
	if err != nil {
		return err
	}
	list, err := c.Accounts(ctx, s, args)
	if err != nil {
		return err
	}
	return a.print(list)
}

func lookup(ctx context.Context, a *app, c *epicgames.Client, args []string) error {
	if len(args) != 1 {
		return errUsage
	}
	s, err := a.signIn(ctx, c)
	if err != nil {
		return err
	}
	found, err := c.AccountByDisplayName(ctx, s, args[0])
	if err != nil {
		return err
	}
	return a.print(found)
}

// The sign-in file.

// errNoSignIn says there is no stored sign-in.
var errNoSignIn = errors.New("there is no stored sign-in")

// defaultSignInPath is where the sign-in is kept unless told otherwise:
// under the user's configuration directory.
func defaultSignInPath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "epicgames-signin.json"
	}
	return filepath.Join(dir, "go-epicgames", "signin.json")
}

// displayPath writes a path under the home directory with ~.
func displayPath(path string) string {
	if home, err := os.UserHomeDir(); err == nil && strings.HasPrefix(path, home+string(filepath.Separator)) {
		return "~" + path[len(home):]
	}
	return path
}

func loadSignIn(path string) (epicgames.SignIn, error) {
	raw, err := os.ReadFile(path) //nolint:gosec // The file is the one the user named.
	if errors.Is(err, os.ErrNotExist) {
		return epicgames.SignIn{}, fmt.Errorf("%w in %s", errNoSignIn, path)
	}
	if err != nil {
		return epicgames.SignIn{}, err
	}
	var s epicgames.SignIn
	if err := json.Unmarshal(raw, &s); err != nil {
		return epicgames.SignIn{}, fmt.Errorf("%s does not hold a sign-in: %w", path, err)
	}
	if s.RefreshToken == "" {
		return epicgames.SignIn{}, fmt.Errorf("%s does not hold a sign-in", path)
	}
	return s, nil
}

// saveSignIn writes the sign-in where only the user can read it, replacing
// the file whole so that a failure does not leave half a sign-in behind.
func saveSignIn(path string, s epicgames.SignIn) error {
	raw, err := json.MarshalIndent(s, "", "  ") //nolint:gosec // Storing the sign-in is what this does.
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".signin-*")
	if err != nil {
		return err
	}
	_, err = tmp.Write(raw)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		return errors.Join(err, os.Remove(tmp.Name()))
	}
	return nil
}
