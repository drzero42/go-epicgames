# go-epicgames

A Go library for reading a player's Epic Games account: signing in, listing the games and DLC
the account owns, reading their catalog details, offers and prices, searching the store, and
reading the player's achievements, hours played and wishlist.

It is unofficial. It is not affiliated with, endorsed by or supported by Epic Games, and the
services it talks to are not a public API: Epic can change them without notice.

## Status

Early, and usable. [docs/epic-games-services.md](docs/epic-games-services.md) describes how the
services work, each statement checked against Epic, and the client is written from it.

Until a `v1`, any release may change the interface.

## Use

```go
c, err := epicgames.New(httpClient)

// Once: the player opens c.AuthorizationCodeURL() in a browser and gives you the code.
signIn, err := c.SignIn(ctx, code)
// Store signIn. It is a secret.

// Each sync: renew the sign-in if it is about to run out, and store it if it was renewed.
signIn, renewed, err := c.Fresh(ctx, signIn)

// What the account owns, with titles, kinds and achievement totals, in a handful of requests.
records, err := c.StoreLibrary(ctx, signIn, epicgames.StoreLibraryParams{
	CatalogItem:  true,
	Achievements: true,
})
```

What the client reads:

| | Calls |
|---|---|
| Signing in | `SignIn`, `Renew`, `Fresh`, `Verify` |
| What an account owns | `Library`, `StoreLibrary`, `LauncherAssets`, `Entitlements` |
| The catalog | `CatalogItems`, `Offers` |
| Searching the store | `StoreSearch`, `StoreSearchPage` |
| Prices | `StorePrices`, `StoreOffers` |
| Achievements | `AchievementTotals`, `Achievements`, `PlayerAchievementTotals`, `PlayerAchievements`, `ProfileAchievementTotals`, `ProfileAchievements` |
| The player | `Playtime`, `Wishlist`, `MyAccount`, `Accounts`, `Profile`, `AccountByDisplayName` |

The client paces its requests and waits out a rate limit, for as long as the `context` and
`WithRateLimitPatience` allow. A call that makes several requests returns what it fetched
together with the error when something fails, and where Epic failed for only some of what was
asked, those are left out of the answer and the rest is returned with an error that is
`ErrPartial`. Failures can be told apart with `errors.Is`: `ErrSignInAgain`, `ErrCodeRefused`,
`ErrCorrectiveAction`, `ErrUnauthorized`, `ErrNotFound`, `ErrPartial`, `ErrRateLimited`,
`ErrUnreachable`, `ErrUnexpectedAnswer` and more.

A call never renews the sign-in on its own: call `Fresh` before a sync. A call that needs a
sign-in and is given none fails without asking Epic.

## Trying it from a terminal

`cmd/epicgames` is a small program that exercises the client and prints what Epic answers as
JSON. There are no binary releases: run it with `go run`, or build it yourself.

```sh
go run github.com/drzero42/go-epicgames/cmd/epicgames@latest login
go run github.com/drzero42/go-epicgames/cmd/epicgames@latest store-library -catalog -achievements
go run github.com/drzero42/go-epicgames/cmd/epicgames@latest progress -all
go run github.com/drzero42/go-epicgames/cmd/epicgames@latest -anonymous prices -country DK <namespace>/<offer id>
go run github.com/drzero42/go-epicgames/cmd/epicgames@latest -anonymous search -country DK -details <keywords>
```

Without arguments it lists its commands. `login` keeps the sign-in in
`~/.config/go-epicgames/signin.json`, readable by you only, or in the file `-signin` or
`$EPICGAMES_SIGNIN` names. That file is a secret: whoever has it reads the account.

## Scope

The client reads, and changes nothing at Epic. It signs in with an authorization code the
player gets from Epic, renews that sign-in, and reads what the player owns, their account,
hours played, wishlist and achievements, what another player lets others see of theirs, and
the catalog and the store's offers and prices. It does not install, launch or update games.

It keeps nothing between calls: the caller holds the sign-in, supplies the HTTP client, and
decides what to store and where.

## Origin

go-epicgames was first written for [Nexorious](https://github.com/drzero42/nexorious), a
self-hosted game collection manager, and does not depend on it.

## Licence

MIT. See [LICENSE](LICENSE).
