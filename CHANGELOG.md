# Changelog

## 0.3.1 (2026-12-30)

### Summary

This release is about knowing when a sign-in has to be renewed. An access token lasts 36 hours, and Epic's store does not refuse an expired one the way its other services do: it answers the call as a success and puts the refusal inside. The library passed that on as an error of no particular kind, so a program that renews its sign-in on `ErrUnauthorized` never did so after a store call such as `Wishlist`.

Such a call now fails with `ErrUnauthorized`, like a call to any other service. Behind the fix are two days of watching sign-ins run out, and `docs/epic-games-services.md` now says what was seen: when an access token ends, how each service refuses it, and what a renewal is refused with once the player has signed out everywhere.

* **Expired access token on store calls:** `errors.Is(err, ErrUnauthorized)` is now true when the store gave nothing and every error it sent has status 401. A partial answer is still `ErrPartial`.
* **Go by `ExpiresAt`:** an access token ends at the `ExpiresAt` its `SignIn` holds. Renewing can make Epic report a later time for older tokens of the same sign-in, but they were refused before it.
* **Signed out everywhere:** a renewal is then refused with the error that is `ErrSignInAgain`, as the library already assumed.
* A `RateLimitError` built without an `Answer` no longer panics.

### Upgrading

`ErrUnauthorized` now matches errors it did not match before. If your program renews the sign-in when it sees it, that now also happens after a store call, and there is nothing to change. If it treated an unrecognised error from `Wishlist`, `MyAccount` or `StoreLibrary` as something else, such as a reason to give up, check that `ErrUnauthorized` is tested first.

## What's Changed
* fix: handle rate limit errors without an answer by @Pablo-Loyola-Tantaruna in https://github.com/drzero42/go-epicgames/pull/7
* docs: record how long an access token lasts and how Epic refuses one past its expiry by @drzero42 in https://github.com/drzero42/go-epicgames/pull/38
* docs: record what a renewal is refused with after the player signs out everywhere by @drzero42 in https://github.com/drzero42/go-epicgames/pull/40
* fix: report a store call refused the access token as ErrUnauthorized by @drzero42 in https://github.com/drzero42/go-epicgames/pull/41

## New Contributors
* @Pablo-Loyola-Tantaruna made their first contribution in https://github.com/drzero42/go-epicgames/pull/7

**Full Changelog**: https://github.com/drzero42/go-epicgames/compare/v0.3.0...v0.3.1

## 0.3.0 (2026-12-29)

### Summary

Until now, the library could find an offer in the store and tell you what it costs, but not where to send someone who wants to see it. An offer carries two slugs that look like the address of its page, and often neither one is. This release gives you the pages Epic itself names for an offer, so you can link to the right one.

Some offers have no page at all, mostly DLC and add-ons. Epic answers with an error for some of them, but the library treats that as an ordinary answer: you get the offer with everything else about it, and the call succeeds.

* **Store pages:** `StoreOffer` has a new field, `OfferMappings`, with the `PageSlug` and `PageType` of each page. It is filled in by `StoreOffers`, by `StoreSearch` and `StoreSearchPage` with `Details`, and by `Wishlist` with `Offers`. If it is empty, the offer has no page or, when the call returned `ErrPartial`, Epic may have failed to give it.
* **Slugs:** `ProductSlug` and `URLSlug` are not reliable for links. If you build links from them, use `PageSlug` instead.
* **More requests for long lists:** `StoreOffers` now fits 26 offers in a request instead of 28 with a country, and 32 instead of 34 without.

## What's Changed
* feat: return an offer's store pages by @drzero42 in https://github.com/drzero42/go-epicgames/pull/35


**Full Changelog**: https://github.com/drzero42/go-epicgames/compare/v0.2.0...v0.3.0

## 0.2.0 (2026-12-29)

### Summary

The first release could tell you about a game once you knew its ids, but it gave you no way to find one. Now you can search the store by title, without signing in, and get back offers with their ids and, if you name a country, their prices. That makes the library useful for games a player doesn't own yet, as well as for reading what is on their account.

The rest of the release is about being able to trust an answer. Epic sometimes delivers part of what you asked for and errors for the rest, and it was hard to tell that from a call that had failed. The library now says which of the two happened and hands you what did arrive. Other failures that used to be misleading now say what actually went wrong.

* **Store search:** `StoreSearch` collects offers up to a maximum you set, and `StoreSearchPage` reads one page. Both take filters and a sort order. Epic only gives the first 10,000 offers of a search; `ErrSearchLimit` tells you when you reach that.
* **Partial answers:** `errors.Is(err, ErrPartial)` means that some of what you asked for came and was returned with the error. `Wishlist` and `Profile` now return what came, too.
* **Redirects:** a redirected request is reported as `ErrUnexpectedAnswer`, with the host in `Error.RedirectedTo`. The store does this when it refuses a user-agent.
* **Command line:** `epicgames search` searches the store from a terminal.
* Smaller fixes, internal clean-up and a fuller description of Epic's services.

### Upgrading

* **`ErrNotFound` matches less than before.** If some of the results came, the error is `ErrPartial`, even when Epic answered 404 for the others. Read `Error.GraphQL` to see what failed.
* **A sign-in without an account id is refused** with `ErrUnauthorized` by the calls that need the id: `Playtime`, `Entitlements`, `EntitlementsPage`, `PlayerAchievements` and `PlayerAchievementTotals`. Nothing is sent to Epic.

## What's Changed
* docs: call it a library for reading a player's Epic Games account by @drzero42 in https://github.com/drzero42/go-epicgames/pull/9
* docs: record the issue tracker, triage labels and domain docs for agent skills by @drzero42 in https://github.com/drzero42/go-epicgames/pull/13
* docs: add the glossary with the term partial answer by @drzero42 in https://github.com/drzero42/go-epicgames/pull/15
* docs: record how offers relate to the library, and the fields found since by @drzero42 in https://github.com/drzero42/go-epicgames/pull/16
* feat: tell a partial answer from a failed call with ErrPartial by @drzero42 in https://github.com/drzero42/go-epicgames/pull/17
* docs: sort what is not yet known by what would settle it by @drzero42 in https://github.com/drzero42/go-epicgames/pull/18
* feat: return a wishlist or profile that came with errors as a partial answer by @drzero42 in https://github.com/drzero42/go-epicgames/pull/19
* docs: record that a second wishlist entry leaves order and isFirstTime null by @drzero42 in https://github.com/drzero42/go-epicgames/pull/20
* docs: record what the privacy level Only Me gives the owner and everyone else by @drzero42 in https://github.com/drzero42/go-epicgames/pull/22
* fix: refuse a call that needs the account id when the sign-in has none by @drzero42 in https://github.com/drzero42/go-epicgames/pull/21
* feat: search the store by title by @drzero42 in https://github.com/drzero42/go-epicgames/pull/28
* fix: report a followed redirect as an unexpected answer by @drzero42 in https://github.com/drzero42/go-epicgames/pull/29
* fix: declare the country when StorePrices is given an empty one by @drzero42 in https://github.com/drzero42/go-epicgames/pull/30
* refactor: decide in one place whether a store call got a partial answer by @drzero42 in https://github.com/drzero42/go-epicgames/pull/31
* refactor: state each variable of a store query once by @drzero42 in https://github.com/drzero42/go-epicgames/pull/32
* docs: record how to cut a release by @drzero42 in https://github.com/drzero42/go-epicgames/pull/33


**Full Changelog**: https://github.com/drzero42/go-epicgames/compare/v0.1.0...v0.2.0

## 0.1.0 (2026-12-28)

## What's Changed
* feat: add the client, a program to try it, and the validated description by @drzero42 in https://github.com/drzero42/go-epicgames/pull/4
* fix!: read an offer whose custom attribute has an object as objValue by @drzero42 in https://github.com/drzero42/go-epicgames/pull/8

## New Contributors
* @drzero42 made their first contribution in https://github.com/drzero42/go-epicgames/pull/4

**Full Changelog**: https://github.com/drzero42/go-epicgames/commits/v0.1.0
