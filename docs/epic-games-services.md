# Epic Games services

How the Epic Games services that hold a player's library work, as far as this client needs them.
The client is written from this page.

**Only marked statements are validated.** Each statement is our understanding until the
prototype has seen Epic do it. A statement Epic confirms gets `[validated YYYY-MM-DD]` after it;
one Epic contradicts is corrected first. What has been seen so far was seen on one account, with
several hundred things in its library. [Not yet known](#not-yet-known) lists what is still open,
and what it would take to settle it.

## Client identity

Every call presents itself as the Epic Games Launcher. The account, launcher, library,
entitlement and catalog services all answer calls made with the client id, secret and first
user-agent below. [validated 2026-12-27]

- **Client id:** `34a02cf8f4414e29b15921876da36f9a`
- **Client secret:** `daafbccc737745039dffe53d94fc76cf`
- **User-agent, all services but the store's GraphQL:**
  `UELauncher/11.0.1-14907503+++Portal+Release-Live Windows/10.0.19041.1.256.64bit`
- **User-agent, the store's GraphQL:** `EpicGamesLauncher/14.0.8-22004686+++Portal+Release-Live`

A sign-in belongs to the client id it was made with: it can only be renewed with the same id and
secret.

The user-agents matter to the store's GraphQL service only, as far as seen. The account, library
and catalog services answered the same with a browser's user-agent, a made-up one and none at all.
[validated 2026-12-27]

The GraphQL service answers a query sent without a sign-in by its user-agent:
[validated 2026-12-29]

| User-agent | Answer |
|---|---|
| The store's, above | 200, JSON |
| A launcher's with a made-up newer version, `EpicGamesLauncher/19.1.2-…` | 200, JSON |
| `go-epicgames-prototype` | 200, JSON |
| Three made-up ones without "epicgames" in them, one of them shaped like the launcher's | 302 |
| The other services', above | 302 |
| A browser's | 302 |
| `curl/8.0`, and none at all | 403 |

- The 302 has `Content-Type: text/html`, a page that loads hCaptcha, and
  `Location: https://store.epicgames.com:443/graphql`. [validated 2026-12-29]
- The 403 has `Content-Type: text/html`, a challenge page, and the header
  `cf-mitigated: challenge`. [validated 2026-12-29]
- A GET to the address in the 302, which is what many HTTP clients send when they follow a 302 to
  a POST, is answered 400 with JSON and the error "GraphQL operations must contain a non-empty
  `query` or a `persistedQuery` extension": the query is lost on the way. That 400 is where
  following the redirect ends, not an answer to the user-agent. [validated 2026-12-29]

Every user-agent answered with JSON had "epicgames" in it, in capitals or not. Whether that is
the rule is not known. A browser's user-agent got the 403 on 2026-12-27, in a request with a
sign-in that would have followed a redirect, and the 302 on 2026-12-29, in one without a sign-in
that would not. Whether Epic changed in between or the requests' differences account for it
cannot be told.

So a user-agent the GraphQL service no longer accepts shows as a 302 to another host or as a 403,
neither of them JSON, and to a client that follows redirects the 302 shows as whatever the other
host answers. Epic has refused or challenged requests over user-agents before; see [What has
changed before](#what-has-changed-before).

Which calls need a sign-in: [validated 2026-12-27]

- The account, library and catalog services, offers included, answer 401 with
  `errors.com.epicgames.common.authentication.authentication_failed` (numeric 1032) when no
  access token is sent.
- The GraphQL service answers a game's achievements and an offer with its price without a
  sign-in. [validated 2026-12-28] The wishlist without one is answered 200 with an entry in
  `errors`, whose message ends `com.epicgames.wishlist.notLoggedIn` after several thousand
  characters of repeated text. [validated 2026-12-28]

## Signing in

### Getting an authorization code

The player opens this address in a browser where they are signed in to Epic:

```
https://www.epicgames.com/id/api/redirect?clientId=34a02cf8f4414e29b15921876da36f9a&responseType=code
```

Epic answers with a JSON document whose `authorizationCode` is the code. A player who is not
signed in is sent there through Epic's login page:

```
https://www.epicgames.com/id/login?redirectUrl=<the address above, URL-encoded>
```

The code is short-lived and works once: a second exchange of the same code is refused, see [A
refused sign-in](#a-refused-sign-in). [validated 2026-12-28]

### Exchanging the code

```
POST https://account-public-service-prod03.ol.epicgames.com/account/api/oauth/token
Authorization: Basic <client id:client secret>
Content-Type: application/x-www-form-urlencoded

grant_type=authorization_code&code=<code>&token_type=eg1
```

The answer is 200 and a JSON document. [validated 2026-12-27] The fields this client uses:

| Field | Meaning |
|---|---|
| `access_token` | Sent as `Authorization: bearer <token>` on every other call |
| `expires_at` | When the access token stops working |
| `refresh_token` | Exchanged for a new sign-in |
| `refresh_expires_at` | When the refresh token stops working |
| `account_id` | The player's Epic account id |
| `displayName` | The player's display name |

All six are present. [validated 2026-12-27] Both times are UTC, written like
`2026-01-02T15:04:05.678Z`. The answer also has `expires_in` and `refresh_expires` (the two
lifetimes in seconds), `token_type` (`bearer`), `client_id`, `internal_client`,
`client_service`, `scope` (a list), `app`, `in_app_id`, `product_id`, `application_id`, `acr`,
`auth_time` and `country`. [validated 2026-12-27]

An access token lasts 36 hours (`expires_in` 129600) and a refresh token 365 days
(`refresh_expires` 31540000). [validated 2026-12-27]

### Renewing

Same request, with `grant_type=refresh_token&refresh_token=<token>&token_type=eg1`. The answer
has the same shape as a new sign-in and replaces it whole. [validated 2026-12-27]

Each renewal gives a new access token and a new refresh token, each with a full lifetime counted
from the renewal. [validated 2026-12-27]

A renewal does not end what it renewed, at least not soon. After a renewal the old access token
still passed the check below, and the old refresh token was accepted four more times, the last 2
minutes 40 seconds after the first renewal. Each time Epic gave another new sign-in, and none of
them ended the others: the sign-in from the first renewal could still be renewed afterwards.
[validated 2026-12-27] The same old refresh token was accepted again 9 hours 55 minutes after
the first renewal, by which time it had been renewed from five times, and again 23 hours 25
minutes after the first renewal. [validated 2026-12-28] Whether it ends later still, short of
its own expiry, is [not yet known](#not-yet-known).

So renewing twice from one stored sign-in is not refused, and leaves two sign-ins alive. A
caller should still store the renewed sign-in before doing anything else with it, so that the
newest one is the one kept.

Using a refresh token again moves the time the check gives the access token it came with. For a
sign-in whose refresh token had been used again 9 hours 52 minutes after the sign-in was made,
[the check](#checking-a-sign-in) gave the old access token an `expires_at` 9 hours 52 minutes
later than the `expires_at` the sign-in itself holds. [validated 2026-12-28] Each use moves it
again: checked just after the refresh token was used 23 hours 26 minutes after the sign-in was
made, the old access token had a whole 36 hours left. [validated 2026-12-28]

The later time is not that one token's alone. A sign-in and the sign-ins renewed from it share a
`session_id`, which [the check](#checking-a-sign-in) gives, and the check gave the same later
`expires_at` for three access tokens of one session: the first sign-in's, the one from the
latest use of its refresh token, and one renewed twice over from the first. Two sign-ins made
from other authorization codes for the same account each had a `session_id` of their own, and
the check gave each the `expires_at` it came with. [validated 2026-12-29]

The later time holds for the newest access token of the session, not for the older ones. The
token from the latest use of the refresh token passed the check 2 minutes 48 seconds before the
later `expires_at`, with an `expires_in` of 168, and 73 seconds after it was refused by the
check, the library service, the catalog and the store's wishlist. [validated 2026-12-30] The
first sign-in's access token, which the check had given the same later time, was already
refused by the check three minutes before it. [validated 2026-12-30]

An older token does outlast the `expires_at` its sign-in holds; by how long is [not yet
known](#not-yet-known). Five minutes after that time the first sign-in's access token got a 200
from the check, though [not an answer of its own](#checking-a-sign-in), and half a minute after
its own the token renewed from it got one too, and an answer from the library service for
[hours played](#hours-played). [validated 2026-12-29] The first was not asked about again
until it was refused, 23 hours later. So a caller should go by the `expires_at` its sign-in
holds: the later one the check gives is good for the session's newest token only.

An access token whose time was not moved ends at the `expires_at` it came with. One that the
check had given that same `expires_at` thirteen hours before was refused by the check 65 seconds
after it, and by the library service, the catalog and the store's wishlist in the minute after
that. A second sign-in, of a session of its own, was refused by the check and the library
service 39 seconds after its `expires_at`, with the same answers. [An access token Epic no
longer accepts](#an-access-token-epic-no-longer-accepts) says how. [validated 2026-12-29]

A sign-in whose access token has ended can still be renewed, and renewing does not bring the old
access token back. 23 minutes after its access token ended, the first of those sign-ins was
renewed from its refresh token: the answer was a new sign-in as any renewal gives, and its
access token passed the check, while the old access token was still refused. The check gave
the new access token a `session_id` other than the one the old token had while it worked, so
sign-ins renewed one from another do not always share a session. [validated 2026-12-29]

### Checking a sign-in

```
GET https://account-public-service-prod03.ol.epicgames.com/account/api/oauth/verify
Authorization: bearer <access token>
```

answers 200 with the token's details while the access token is good. [validated 2026-12-27] The
details are `token` (the access token itself), `session_id`, `account_id`, `display_name` (not
`displayName`), `expires_at`, `expires_in`, `token_type`, `client_id`, `internal_client`,
`client_service`, `scope`, `app`, `in_app_id`, `product_id`, `application_id`, `acr`,
`auth_time` and `auth_method`. [validated 2026-12-27]

The answer is not always about the token that was sent, nor always fresh. For an access token
past the `expires_at` its sign-in holds, in a session whose time had been
[moved later](#renewing), the check answered 200 with another token of the same session in
`token`: the one from the latest use of the refresh token. Before that time the same token had
got itself back. The answers were also the same in every byte as the one that newer token had
been given 25 minutes before, `expires_in` included, though each came with a `Date` header of
its own, and the newer token got that answer again too. Until then `expires_in` had counted
down from one request to the next. [validated 2026-12-29] A day later the check was not
repeating it: the newer token got an answer of its own, with an `expires_in` that fitted the
time left. [validated 2026-12-30] So `token` and `expires_in` in the check's answer cannot be
relied on, and neither can its `expires_at` for any but the session's newest token, as
[above](#renewing); why Epic repeats an answer is [not yet known](#not-yet-known).

### A refused sign-in

Epic reports a failure as a JSON document with an `errorCode`, an `errorMessage` and a
`numericErrorCode`. [validated 2026-12-27] The document also has `originatingService`, the
service that refused, such as `com.epicgames.account.public`, `com.epicgames.catalog.public` or
`library-service`, and `intent`, which was `prod` on all but one answer. Most have
`messageVars`, a list; the catalog's `errors.com.epicgames.common.not_found` had none. A
refusal from the token address has two fields more: `error`, which was `invalid_grant` for a
wrong code and for a wrong refresh token alike, and `error_description`, the same text as
`errorMessage`. [validated 2026-12-28] The ones that matter:

- `errors.com.epicgames.account.oauth.authorization_code_not_found`, with status 400 and numeric
  code 18059: the authorization code is not one Epic knows. A made-up code gets this answer.
  [validated 2026-12-27] So does a code that has already been exchanged: the answer is the same
  in every part, so a spent code cannot be told from one that never existed.
  [validated 2026-12-28] Offering a spent code again does no harm: the sign-in the code gave
  still passed the check and could still be renewed afterwards, and an older sign-in of the same
  account still passed the check. [validated 2026-12-28]

- `errors.com.epicgames.account.auth_token.invalid_refresh_token`: the refresh token is spent,
  expired or revoked. The player must sign in again. A made-up refresh token gets it with status
  400 and numeric code 18036, and a message ending "Reason: INVALID_FORMAT".
  [validated 2026-12-27] A refresh token that was once good gets the same status and codes
  after the player has signed out everywhere on Epic's site, with a message ending "Reason:
  TOKEN_NOT_FOUND". It was so for the refresh token of a sign-in that had passed the check two
  minutes before, and for one of an older session whose access tokens had already ended. The
  message names the token by a 32-character id, not by the token itself, and `messageVars`
  holds that id and the reason. [validated 2026-12-30] What a refresh token past its 365 days
  gets has not been seen.

  Signing out everywhere ends access tokens too: the access token of the sign-in that had just
  passed the check was refused by it afterwards, as [an access token past its
  time](#an-access-token-epic-no-longer-accepts) is. [validated 2026-12-30]
- `errors.com.epicgames.oauth.corrective_action_required`: Epic wants the player to do something
  first, such as accept a new EULA or privacy policy, on Epic's own site. The sign-in is not
  dead; it is refused until they have.

### An access token Epic no longer accepts

An access token past its time is answered 401, and not the same by every service:
[validated 2026-12-29]

- [The check](#checking-a-sign-in) answers `errors.com.epicgames.common.oauth.invalid_token`
  (numeric 1014), with the message "The OAuthToken you are using is not valid".
- The library service and the catalog answer
  `errors.com.epicgames.common.authentication.token_verification_failed` (numeric 1031), with
  the message "Sorry we couldn't validate your token. Please try with a new token."
- The GraphQL service answers 200. For the wishlist, `data.Wishlist.wishlistItems` was null and
  `errors` had one entry with `status` 401, the message `WishlistQuery/wishlistItems: Request
  failed with status code 401`, and a `serviceResponse` holding
  `token_verification_failed` and 1031 with the message "Something went wrong." So here the
  refusal is in the entry's `status`, not in the answer's own.

Each of the three 401 answers has `X-Epic-Error-Code` and `X-Epic-Error-Name` headers holding
the numeric code and the `errorCode`. [validated 2026-12-29] Neither code is the one an answer
without any token has, which is `authentication_failed` (numeric 1032).

## The library

Two services list what an account owns.

### Launcher assets

```
GET https://launcher-public-service-prod06.ol.epicgames.com/launcher/api/public/assets/Windows?label=Live
```

One answer, not paged: a JSON list of the things the account can install on that platform.
Several hundred came in one answer for `Windows`. [validated 2026-12-27] Each has `appName`,
`namespace`, `catalogItemId`, `buildVersion`, `assetId` and `labelName`. About half have
`metadata`, an object seen with `installationPoolId`, `update_type` and `hasDependencyConfig`;
about one in ten has `sidecarRvn`, a number; a few have `sdMetaHash`. [validated 2026-12-27]
`Windows` in the address is the platform: `Mac` is asked for the same way, and the caller
chooses which. [validated 2026-12-27] `Win32` is a platform of its own, with its own records. A
platform the account has nothing for, or one that does not exist, gets 200 and an empty list, so
a mistyped platform is not an error. `Android` and `iOS` got empty lists too, though the library
has `Android` things. [validated 2026-12-27]

It lists only what can be installed on the platform asked for, so it misses things: the library
service below had everything the `Windows` and `Mac` answers had, and more.
[validated 2026-12-27]

### Library items

```
GET https://library-service.live.use1a.on.epicgames.com/library/api/public/items?includeMetadata=true
```

Paged: the records are the list `records`, and the answer's `responseMetadata.nextCursor`, when
present, is sent back as `cursor` for the next page. The last page has no `nextCursor`.
`responseMetadata` also has a `stateToken` on every page. [validated 2026-12-27] With no `limit`
given, a page held between 50 and 124 records, not a fixed number. [validated 2026-12-27]

Each record has `namespace`, `catalogItemId`, `appName`, `productId`, `sandboxName`,
`sandboxType`, `recordType`, `acquisitionDate`, `dependencies` (a list), `country` and
`platform` (a list: `Windows`, `Win32`, `Mac`, `Android` and `iOS` were seen). A few also have
`availableDate`. [validated 2026-12-27]

Without `includeMetadata=true` the answer has no `nextCursor`, so the pages after the first
cannot be reached: the client always sends it. [validated 2026-12-27]

The service also takes: [validated 2026-12-27]

- `includeNs=<namespace>`: only that namespace's records, and one for each thing: a namespace
  with 12 records in the whole list, two of them second records of things already listed, gave
  10. [validated 2026-12-28]
- `excludeNs=<namespace>`: every record but that namespace's.
- `platform=<platform>`: only records that have that platform in their `platform` list.
- `limit=<n>`: a smaller page. It does not count records: `limit=10` gave 12. Above 100 it makes
  no difference: `limit=1000` and `limit=5000` gave the 100 records a page has without it.
- `includeCategories=<category>`: only records whose [catalog item](#items) has that category.
  Of 602 records, `games` gave 542, `addons` 55, `applications` 553, `public` 249 and `software`
  2, each the records whose catalog item had it. Given more than once it gives the records that
  have any of them: `games` and `addons` together gave 597. Two categories in one value, with a
  comma between, gave nothing, and so did a category that does not exist, neither with an
  error. [validated 2026-12-28]

A page can be empty and not the last. The filters leave the pages where they were and take
records out of them: with `includeCategories=software` the six pages held 0, 0, 2, 0, 0 and 0
records, and all but the last had a `nextCursor`. [validated 2026-12-28] So the client goes on
until there is no `nextCursor`, whatever a page holds.

The same namespace and catalog item id can come in more than one record, with different
acquisition dates. The client gives every record, as Epic does. [validated 2026-12-27]

It is not limited to one platform: most of the things it had and the launcher assets lacked were
`Android` only. [validated 2026-12-27]

`acquisitionDate` is when the account got the thing.

Records worth knowing about. The account the prototype used had none of these: every record was
`recordType` `APPLICATION`, `sandboxType` `PUBLIC`, with an `appName`, and none was in `ue`. So
these three are still our understanding:

- **Namespace `ue`** is Unreal Engine marketplace content, not games.
- **`sandboxType` `PRIVATE`** is something not released to the public; the catalog refuses to
  describe it (see below).
- **No `appName`**, or an `appName` of `1`: nothing a launcher could start. The account still
  owns it, so the client lists it and says what it is.

### Library items from the store

The store's [GraphQL service](#achievements) gives the same library records, and with each
record the catalog's description of the thing and the game's achievement totals:
`Library.libraryItems`, with the player's sign-in. [validated 2026-12-28]

It holds `records` and `responseMetadata`, which has `nextCursor` and `stateToken`. It takes
`cursor`, a string, for the next page; the last page has a null `nextCursor`. A library of about
600 records came in six requests, each answered in about a second, and held the same things the
library service gave. [validated 2026-12-28]

A record has `namespace`, `catalogItemId`, `appName`, `productId`, `sandboxName`, `sandboxType`,
`recordType`, `acquisitionDate`, `availableDate` and `dependencies` (each with `namespace` and
`catalogItemId`), as from the library service. It has no `country` and no `platform`.
[validated 2026-12-28] It has two things more:

- **`catalogItem`:** the thing's catalog item, present on every record. Found on it: `id`,
  `namespace`, `title`, `description`, `longDescription`, `developer`, `itemType`, `status`,
  `entitlementName`, `entitlementType`, `creationDate`, `lastModifiedDate`, `eulaIds`,
  `technicalDetails`, `categories` (`path`), `keyImages` (the eight fields the catalog gives),
  `releaseInfo` (`appId`, `platform`, `dateAdded`), `customAttributes` (here a list, each with
  `key`, `value` and `type`), `ageGatings`, `mainGameItem`, `dlcItemList` and `offers`.
  [validated 2026-12-28]
- **`achievements`:** the game's totals, with the fields [a game's
  achievements](#a-games-achievements) have for the game and its sets. For a game without
  achievements the fields are null, as there. [validated 2026-12-28] It does not give the list
  of achievements: `achievements` can be asked for, with the fields it has there, and was null
  for a game with 117. [validated 2026-12-28]

The catalog item's times are not written as the other services write them. `creationDate`,
`lastModifiedDate`, a picture's `uploadedDate` and a release's `dateAdded` are each a string
holding the milliseconds since 1970, such as `"1767366245678"`; `dateAdded` is null on some
releases. The record's own `acquisitionDate` and `availableDate` are written out as in the
library service, and `availableDate` is null on most records. [validated 2026-12-28] `eulaIds`
and `technicalDetails` are null where the item has none. `ageGatings` and `offers` hold objects:
an entry of `offers` has `id` and `namespace`. [validated 2026-12-28] `ageGatings` is a list
here, empty on most items, with one entry for each rating system. An entry has `ratingSystem`,
`ageControl`, `gameRating`, `title`, `descriptor`, `element` and `ratingImage`, with the values
the catalog service gives, and not the other fields [the catalog service](#items) has on one.
[validated 2026-12-28]

A page can come with errors beside it. Once, a page's answer had status 200, all its records,
and five entries in `errors` saying `Library/LibraryItem/catalogItem: socket hang up` with
`status` 500, each for one record whose `catalogItem` was null. The same request made again was
answered whole. [validated 2026-12-28]

So one pass over the library this way gives each thing's title, kind and platforms and whether
it has achievements, in six requests where the catalog service needed one request per namespace,
several hundred for the same library. [validated 2026-12-28]

What it gives less of than the catalog service: [validated 2026-12-28]

- `mainGameItem` and the entries of `dlcItemList` came with their `id` only; `title` was null. A
  DLC is still told by its `mainGameItem`.
- `offers` was an empty list on all but one of the first 100 records, so it does not lead from a
  thing to what the store sells it as.

It takes `params`, an object that accepts `includeNs` and `excludeNs` (lists of namespaces),
`platform`, `limit`, `includeMetadata` and `includeCategories`. [validated 2026-12-28]
`includeNs` with one namespace gave only that namespace's records. [validated 2026-12-28] The
type of `params` is `LibraryItemParams`. The others do what they do at [the library
service](#library-items): [validated 2026-12-28]

- `excludeNs` with one namespace gave every record but that namespace's.
- `platform` `Mac` gave 115 of 602 records, each with a release for `Mac`.
- `limit` 10 gave pages of 8 to 21 records, and `limit` 1000 the pages it gives without one.
- `includeCategories` takes one category or a list: `addons` gave 55 records, and `games` and
  `addons` 597.
- `includeMetadata` false gave a null `responseMetadata`, so no way to the next page.

`Launcher.libraryItems` exists too and answered with an error, "Request failed with status code
404". [validated 2026-12-28]

### Entitlements

```
GET https://entitlement-public-service-prod08.ol.epicgames.com/entitlement/api/account/<account id>/entitlements?start=<n>&count=1000
```

Paged by `start` and `count`. The answer is a JSON list; several hundred records came in one
answer with `count=1000`. [validated 2026-12-27] With no `count` a page is 100 records. A
`start` near the end gives the records that are left, so a page shorter than `count` is the
last. [validated 2026-12-27]

It is a different kind of list, not a wider one. Each record has `id`, `entitlementName`,
`namespace`, `catalogItemId`, `accountId`, `identityId`, `entitlementType`, `grantDate`,
`consumable`, `status`, `active`, `useCount`, `originalUseCount`, `platformType`, `created`,
`updated`, `groupEntitlement` and `readFromCache`, and most have `country`; about half have
`store`. [validated 2026-12-27] Its `catalogItemId` is not the library's: none of the catalog
item ids it gave was a catalog item id in either list above, though all but one of its
namespaces were namespaces in the library. The one looked up in the catalog was an item of its
own kind (see [Items](#items)). Almost every record was of `entitlementType` `AUDIENCE`, and
there was close to one per namespace, not one per thing owned. [validated 2026-12-27] So it
cannot be matched to the other lists thing by thing, only by namespace.

### Which to use

No one list is enough.

Library items gave everything the launcher assets gave, and more, with the acquisition date, so
the launcher assets add nothing to it. [validated 2026-12-27] The catalog had an item for every
thing it listed. [validated 2026-12-27]

But library items does not show everything an account owns. A free add-on with nothing to
install, which the store showed as owned, was in no library record: it showed only as an
entitlement. [validated 2026-12-27]

An entitlement names an item of the `audience` kind, which carries an internal title. The
namespace's [offers](#offers) say what it stands for: an offer lists the `audience` items it
grants, so an entitlement belongs to the offer that has its item. [validated 2026-12-27] An item
can be granted by more than one offer, such as two editions of a game. [validated 2026-12-27]

Seen this way, in the namespaces where an account had more than one entitlement and the
namespace had offers, the entitlements were: [validated 2026-12-27]

- the base game, an edition of it, or a DLC that the library also lists;
- an add-on the account owns that the library does not list (offer type `ADD_ON`, price 0);
- a hidden, free add-on that can only be redeemed by code, granted to the account long after it
  got the game;
- a second item of the base game's own offer, so nothing more than the game;
- the item of no offer the namespace has now: about one entitlement in three.

So more than one entitlement in a namespace does not by itself mean a DLC, and many of them are
explained by no offer. A namespace can also have no offers at all.

The client therefore offers each list as its own call, and does not merge them.

## The catalog

Neither library list says what a thing is called or what kind of thing it is. The catalog does,
for one namespace at a time.

### Items

```
GET https://catalog-public-service-prod06.ol.epicgames.com/catalog/api/shared/namespace/<namespace>/bulk/items?id=<catalog item id>&includeDLCDetails=true&includeMainGameDetails=true&country=US&locale=en
```

`country` and `locale` are the caller's choice: they decide the language of the texts and which
regional details Epic gives. Both can be left out. [validated 2026-12-28]

`includeDLCDetails` and `includeMainGameDetails` are a choice too, and a costly one. Asked for a
game with many DLC and one of its DLC: [validated 2026-12-28]

- **Neither:** 3 kB. The DLC's `mainGameItem` and the game's `dlcItemList` are null, so nothing
  says which of the two is a DLC.
- **`includeMainGameDetails=true` only:** 7 kB. The DLC has its `mainGameItem` and a
  `mainGameItemList`.
- **Both:** 300 kB. The game also has its `dlcItemList`, of 161 whole items.

So a caller that only needs to tell DLC from games asks for the main game details alone.

The answer is a JSON object keyed by catalog item id. [validated 2026-12-27] The fields we
expect on an item:

| Field | Meaning |
|---|---|
| `id`, `namespace`, `title` | What it is |
| `description`, `longDescription` | Its texts, in the locale asked for |
| `developer`, `publisher` (or a seller) | Who made and sells it |
| `keyImages` | Its pictures, each with a `type` (cover, logo, …) and an address |
| `creationDate`, `lastModifiedDate` | When the catalog entry was made and last changed |
| `categories` | A list of `{"path": …}`: `games`, `applications`, `software`, `digitalextras`, `mods`, … |
| `mainGameItem` | Present on DLC: the game it belongs to, whose `id` is that game's catalog item id |
| `dlcItemList` | On a game: its DLC |
| `releaseInfo` | Per-platform release details, including the app's name |
| `customAttributes` | Free-form details, such as a third-party launcher the game needs |

**DLC** is an item with a `mainGameItem`. Its parent is the item with that id.

A library can hold a DLC without its game: about a quarter of the DLC in one library belonged to
a game the library did not have. [validated 2026-12-27]

What was seen, on 12 items of one namespace (a game and its ten DLC from the library, and the
item the account's entitlement in that namespace names), with `country=US&locale=en`:
[validated 2026-12-27]

- Every item had `id`, `namespace`, `title`, `description`, `developer`, `creationDate`,
  `lastModifiedDate`, `categories` and `releaseInfo`. The game and the DLC had `keyImages` and
  `customAttributes`. None had `longDescription`, `publisher` or a seller.
- A `keyImages` entry has `type`, `url`, `alt`, `width`, `height`, `size`, `md5` and
  `uploadedDate`.
- A `releaseInfo` entry has `id`, `appId` and `platform` (a list). `appId` is the `appName` the
  library gives for the item.
- A `customAttributes` entry is an object with a `type` and a `value`, under the attribute's
  name.
- The game's categories were `games` and `applications`; each DLC's was `addons`.
- The entitlement's item had the categories `audience` and `public`, an `entitlementType` of
  `AUDIENCE`, an empty `releaseInfo`, and no pictures. It is not a game or a DLC: it stands for
  the right to the namespace.
- Each DLC had a `mainGameItem`, which is the whole item of the game and not only its id, and a
  `mainGameItemList` holding the same. The game had a `dlcItemList` of whole items, and an empty
  `mainGameItemList`.
- Fields the table lacks: `developerId`, `itemType`, `status`, `entitlementName`,
  `entitlementType`, `applicationId`, `ageGatings`, `endOfSupport`, `requiresSecureAccount` and
  `unsearchable`.

Over a whole library of several hundred things: [validated 2026-12-27]

- Every item had `id`, `namespace`, `title`, `description`, `developer`, `developerId`,
  `categories`, `keyImages`, `releaseInfo`, `customAttributes`, `creationDate`,
  `lastModifiedDate`, `itemType`, `status`, `entitlementName`, `entitlementType`, `ageGatings`,
  `endOfSupport`, `unsearchable` and `mainGameItemList`.
- Some had `applicationId`, `eulaIds`, `requiresSecureAccount`, `selfRefundable`,
  `longDescription` (a few items), `technicalDetails`, `dependedByDlcItemList`,
  `legalFooterText` and `esrbGameRatingValue`. None had a `publisher` or a seller: the
  publisher's name is on the offer, not the item.
- A `releaseInfo` entry can also have `dateAdded`, `compatibleApps`, `releaseNote` and
  `versionTitle`. Its platforms were `Windows`, `Win32`, `Mac`, `Android` and `iOS`.
- `keyImages` types were mostly `DieselGameBox` and `DieselGameBoxTall`; also
  `DieselGameBoxLogo`, `DieselGameBoxWide`, `Thumbnail`, `OfferImageWide`, `OfferImageTall` and
  a few others.
- `customAttributes` held some sixty different names. The common ones: `FolderName`,
  `CanRunOffline`, `RequirementsJson`, `MonitorPresence`, `PresenceId`, `UseAccessControl` and
  `CloudSaveFolder`. A game that needs another launcher has `ThirdPartyManagedApp` or
  `ThirdPartyManagedProvider`.
- `ageGatings` is an object keyed by rating system (`PEGI`, `ESRB`, `USK`, …), empty on most
  items. An entry has `ratingSystem`, `ratingSystemDescription`, `ageControl` (a number),
  `gameRating`, `title`, `descriptor` and `element` (each a string with commas between),
  `descriptorIds` and `elementIds` (lists of numbers), `isIARC`, `isTrad`, `ratingImage` and
  `rectangularRatingImage`. [validated 2026-12-28]

The table is what we expected before looking; the lists above are what Epic gave.

One request takes several ids, as repeated `id` parameters: `id=<a>&id=<b>`. 119 different ids
in one request were all answered. [validated 2026-12-27] What limits a request is the length of
its address: one of 15,988 bytes was answered and one of 16,708 was refused with status 414 and
an HTML page, not Epic's error document. [validated 2026-12-27] That is room for about 400 ids.
One request is for one namespace, so a library costs about one request per namespace, not one
per item.

A game's `dlcItemList` is not a list of its DLC only. Over the games of a whole library, fewer
than half of its entries had an `addons` category and almost as many were `audience` items; the
rest were other things of the namespace, such as other editions of the game. Many of the
`addons` items have an empty `releaseInfo`: nothing to install. [validated 2026-12-27]

An id the catalog does not have in that namespace, whether made up or belonging to another
namespace, is left out of the answer without an error: the answer is still 200, and is `{}` when
none of the ids is known. [validated 2026-12-27] So an item missing from the answer is how the
client learns the catalog does not have it.

One item can also be asked for by itself, at
`…/catalog/api/shared/namespace/<namespace>/items/<catalog item id>`: the answer is the item,
not an object keyed by its id. [validated 2026-12-28]

The catalog answers 403 for an item in a `PRIVATE` sandbox.

### Offers

```
GET https://catalog-public-service-prod06.ol.epicgames.com/catalog/api/shared/namespace/<namespace>/offers?start=<n>&count=1000
```

Paged by `start` and `count`. Lists what the store sells in a namespace: the base game, its
editions, its DLC. An offer is what a store page shows, and is a different thing from the
catalog item an account owns.

The answer is an object with the offers in `elements` and a `paging` object holding `start`,
`count` and `total`. 119 offers came in one answer with `count=1000`. [validated 2026-12-27]
With no `count` a page is 10 offers. `total` is the number of offers in the namespace, so the
client knows when it has them all. A `count` of 5000 is refused with status 400 and
`errors.com.epicgames.catalog.invalid_count`. [validated 2026-12-27]

Seen over four namespaces: [validated 2026-12-27]

- An offer has `id`, `namespace`, `title`, `description`, `longDescription`, `offerType`,
  `status`, `categories`, `keyImages`, `seller` (with `id` and `name`), `developerDisplayName`,
  `publisherDisplayName`, `urlSlug`, `effectiveDate`, `viewableDate`, `releaseDate`,
  `creationDate`, `lastModifiedDate`, `customAttributes`, `tags` (a list of numbers),
  `supportedPlatforms`, `isCodeRedemptionOnly` and `purchaseLimit` (-1 where there is none).
- Every offer also had `title4Sort`, `internalName`, `isFeatured`, `unsearchable`, `freeDays`,
  `priceTier`, `recurrence`, `recurringPrice`, `maxBillingCycles`, `refundType`, `upgradeMode`,
  `merchantGroup`, `fraudItemType`, `taxSkuId`, `fulfillToGroup`, `ignoreOrder`, `shareRevenue`,
  `shareRevenueWithUnderageAffiliates`, `allowPurchaseForPartialOwned` and
  `partialItemPrerequisiteCheck`.
- Some had `alias`, `pcReleaseDate`, `expiryDate`, `visibilityType`, `assembleMode`,
  `priceCalculationMode`, `releaseOffer`, `selfRefundable`, `prePurchase`, `numOfCodes`,
  `billingCycle`, `subscriptionName`, `technicalDetails`, `legalFooterText`,
  `approximateReleasePlan` (an object, with `releaseDateType` or empty), `countriesBlacklist`,
  `roleNamesToGrant` and `allDependNsOfferIds` (lists of strings), `subOfferDependencies` (each
  with `nsOfferId` and `participationMode`), and `externalLinks`, `platformWhitelist` and
  `platformBlacklist`, lists that were always empty.
- A `customAttributes` entry here has an `objValue` beside its `type` and `value`. It is usually
  a string, but not always: on an entry named `contentNotes`, of `type` `JSON`, `value` was a
  string and `objValue` an object with one key, `summary`, holding a string. [validated 2026-12-28]
- Every time, on offers as on catalog items, is written like `2026-01-02T15:04:05.678Z`.
- `offerType` was one of `BASE_GAME`, `EDITION`, `DLC`, `ADD_ON`, `IN_GAME_PURCHASE` and
  `OTHERS`.
- `items` lists what the offer grants. Every item seen there was of the `audience` kind, and an
  offer had one or two. Over 32 namespaces that did not hold: an offer had up to 13 items, and
  about one item in sixteen was not an `audience` item, nearly all of them in one namespace,
  where they were bundles, in-game things and, twice, the game's own catalog item.
  [validated 2026-12-28]
- An entry of `items` is a whole catalog item, with the fields [the items call](#items) gives.
  It can have four fields more. `nsMajorItems` is a list of strings, each a namespace and a
  catalog item id with a colon between; what it named was other `audience` items and items the
  library did not hold, often in another namespace, and never a game the library held.
  `nsDependsOnDlcItems` is a list that was always empty. `entitlementStartDate` and
  `entitlementEndDate` are times, on a few items; the end was always null.
  [validated 2026-12-28]
- Not everything listed is on sale to the public: some offers are hidden by their categories or
  are for code redemption only, and some are the developer's own.

The list takes `itemId=<catalog item id>`: only the offers that have that item in `items`. An
`audience` item of a game's offer gave that one offer, a made-up id gave none, and `total`
counts what is left. [validated 2026-12-28] So one request says which offers an
[entitlement](#entitlements) belongs to.

### From an offer to what the library holds

Nothing leads from a base game's offer to the game in the library but the namespace they share.
[validated 2026-12-28] What was tried:

- **The offer's `items`.** Asked for the offers that have a game's own catalog item
  (`itemId`), the catalog gave none. Over 782 offers in 32 namespaces, no offer of type
  `BASE_GAME` or `EDITION` named a catalog item the library held, in `items` or anywhere else
  in the offer. The two exceptions were offers of another type in one namespace, whose item was
  the game itself.
- **The `audience` item.** Asked of the catalog with the main game details, a base game's
  `audience` item has no `mainGameItem`.
- **The store.** `Catalog.catalogOffer` gives the same `items`, and its other fields (see
  [prices from the store](#prices-from-the-store)) name pages of the store, not catalog items.

For a DLC there is a way, through the game. The `audience` item a DLC's offer grants can have
the game as its `mainGameItem`, in the offers list as in the items call, and the game's
`dlcItemList` then holds that `audience` item. [validated 2026-12-28] So a game's `dlcItemList`,
asked of the offers list one `itemId` at a time, gives the offers of its DLC. It does not hold
for every DLC: of 608 offers of type `DLC` or `ADD_ON`, 48 had an item with a main game. And it
leads to the game, not to the DLC as the library holds it.

Nothing leads from a DLC's offer to the DLC in the library either. Asked for the offers that
have it, each of the 45 add-ons of one library gave none. In a namespace where the library held
nine DLC of a game, the DLC and the `audience` item of the offer selling it shared no id, and
neither named the other: the `audience` item had no `mainGameItem`, and its `nsMajorItems` named
other `audience` items. [validated 2026-12-28] So an owned DLC and the offer that sells it are
matched only by namespace and title, which is the caller's to do.

### Prices

An offer has a price, which depends on the country and changes with sales.

Each offer in the list above carries `basePrice`, `currentPrice`, `price`, `currencyCode`,
`basePriceCurrencyCode` and `currencyDecimals`. Asked for with no country, the prices came in
USD, as whole numbers of cents (1999 for 19.99). [validated 2026-12-27]

The offers list takes `country` and `locale`, as the items call does. With `country=DK`,
`currentPrice` and `price` came in DKK (`currencyCode`), with `vatIncluded` true, while
`basePrice` stayed the USD amount, as `basePriceCurrencyCode` says. [validated 2026-12-27] So
`basePrice` is not the regular price in the country's currency.

`currentPrice` and `price` do not follow a sale. For an offer the store sold at half price, both
still held the regular price in DKK. [validated 2026-12-28] The sale price comes from the store,
below.

### Prices from the store

The store's GraphQL service gives one offer, with what it costs now, and needs no sign-in:
`Catalog.catalogOffer`, given `namespace` and `id`, both strings, where `id` is the offer's id
from the offers list. [validated 2026-12-28]

Its `price` takes `country`, a string, and must be given it. It holds `totalPrice`, with
`originalPrice`, `discountPrice`, `discount` and `currencyCode`. [validated 2026-12-28]

- **`originalPrice`:** the regular price in the country's currency, in hundredths: 5900 for
  59.00 DKK. It is the amount the catalog service gives as `currentPrice` for that country.
- **`discountPrice`:** what the offer costs now. It equals `originalPrice` when the offer is not
  on sale.
- **`discount`:** the difference between the two, 0 when not on sale.

[validated 2026-12-28] With `country` `US` the same offer came in USD. [validated 2026-12-28]

One request can ask for several offers, by naming `catalogOffer` more than once under `Catalog`,
each under an alias, up to [what one request may hold](#what-one-request-may-hold): 60 offers,
or fewer when many fields are asked of each. Sixty offers with their prices were answered in
about 0.4 seconds. [validated 2026-12-28]

An offer Epic does not have does not fail the others. Its alias is null in `data`, and `errors`
has an entry for it with `status` 404, the message `CatalogQuery/catalogOffer: Request failed
with status code 404`, and a `path` naming the alias, such as `["Catalog","n1"]`. The entry's
`serviceResponse` holds the catalog service's own error,
`errors.com.epicgames.catalog.offer_not_found`. [validated 2026-12-28]

The offer also has these fields: `id`, `namespace`, `title`, `description`, `longDescription`,
`offerType`, `status`, `effectiveDate`, `expiryDate`, `releaseDate`, `isCodeRedemptionOnly`,
`productSlug`, `urlSlug`, `url`, `developer`, `seller` (`id`, `name`), `keyImages` (`type`,
`url`), `items` (`id`, `namespace`), `categories` (`path`), `tags` (`id`, `name`) and
`customAttributes` (`key`, `value`). [validated 2026-12-28] An entry of `items` also has `title`,
`categories` (`path`), `releaseInfo` (`appId`) and `mainGameItem` (`id`). `linkedOfferId`,
`linkedOfferNs` and `linkedOffer` (an offer) were null on a base game and on a DLC.
[validated 2026-12-28] The offer also has `offerMappings`, [its store pages](#an-offers-store-pages).
It has more fields than these: the service does not list them, so each was found by asking for it.

### An offer's store pages

An offer's `offerMappings` is a list of the store pages that show it, each with `pageSlug` and
`pageType`. Base games and bundles had one page, of type `productHome`; editions, DLC and add-ons
had one of type `offer`. [validated 2026-12-29]

An offer without a page comes in one of two ways:

- **An empty list**, with no error: 27 of the 40 DLC in a search by type alone.
  [validated 2026-12-29]
- **A null with a 404.** The offer comes with its other fields and a null `offerMappings`, and
  `errors` has an entry with `status` 404, the message `CatalogOffer/offerMappings: Request failed
  with status code 404`, and a `serviceResponse` holding the error `errors.com.epicgames.not_found`.
  10 of the same 40 were answered so. Through [a search](#searching-the-store) the entry's `path`
  was `["Catalog","searchStore","elements",3,"offerMappings"]`, and through `Catalog.catalogOffer`
  `["Catalog","n0","offerMappings"]`. The other offers in the request came as they do otherwise,
  one with its page, and one Epic does not have as a null with a 404 of its own, at
  `["Catalog","n2"]`. [validated 2026-12-29]

The offer's `productSlug` and `urlSlug` are not its page's address. Compared with the `pageSlug`,
40 offers of each kind, either of them was the same for none of the newest base games, 29 of the
base games found for `the`, 9 of the newest editions and 31 of the newest DLC.
[validated 2026-12-29]

`catalogNs` has `mappings`, which lists every page of the namespace, whichever offer is asked
about. [validated 2026-12-29]

### Searching the store

The store's GraphQL service finds offers by title, and needs no sign-in: `Catalog.searchStore`. It
holds `elements`, a list of offers, and `paging`. [validated 2026-12-28]

An element is the store's own kind of offer, the type
[`Catalog.catalogOffer`](#prices-from-the-store) gives, so it takes the fields listed there, the
price among them, and has none of its own. [validated 2026-12-28] The `price` of an element takes a
`country` of its own, and is null, with no error, for one Epic does not know. [validated 2026-12-28]

No argument is required. With none, or with `keywords` null or empty, the search finds the whole
store, about 31,000 offers. [validated 2026-12-28] A search that finds nothing gives an empty `elements`
and a `total` of 0, with no error. [validated 2026-12-28]

**Paging.** `paging` holds `start`, `count` and `total`, and no other field was found.
[validated 2026-12-28]

- **`count`** is how many offers a page asks for. A page is 40 offers when it is not given or 0,
  and never more: 41, 100, 1000 and 5000 each gave 40, and `paging` then says 40. A negative one is
  refused with `errors.com.epicgames.catalog.invalid_count`. [validated 2026-12-28]
- **`start`** asks for the page beginning with that offer, counted from 0. A negative one counts as
  0. [validated 2026-12-28]
- **The last page** holds fewer offers than `count`, or just as many: it is the one where `start`
  and `count` together reach `total`. `count` in `paging` is still that of a
  full page. A page past the last is empty, with no error. Followed 40 at a time, a search with
  556 offers gave each of them once. [validated 2026-12-28]
- **Only the first 10,000** offers found can be read. A `start` for which the page would end past
  them gives the last 40 of them again, or the last `count`, with no error. `total` is still the
  whole number, and only `start` in `paging` tells, being lower than the one asked for: 9960 for a
  `start` of 9961, 10,000 or 31,200. [validated 2026-12-28]

**What is found.** `keywords`, a string, is matched without regard to case, and an offer must have
all the words: `hades` found six offers and `hades soundtrack` three of them. Near misses count:
`hadse` found the same six. What is found need not have the word in its title: `supergiant`, a
developer's name, found that developer's games. [validated 2026-12-28]

**The other arguments** are strings unless said otherwise, and each narrows, orders or words what
is found: [validated 2026-12-28]

- **`country`:** the country whose prices `priceRange` and an order by price go by. Without one
  they were the ones for `US`. It did not change what was found or what was on sale. One Epic does
  not know, such as `ZZ` or an empty string, is refused with
  `errors.com.epicgames.catalog.invalid_country_code`, and a lower-case `dk` with
  `errors.com.epicgames.catalog.open_search_error`.
- **`locale`:** the language of the texts, and of the texts searched: with `de` the descriptions
  came in German, and `Hexer` found 13 offers where it found one with `en-US`. Without one, and for
  one Epic does not know, the texts are English.
- **`namespace`:** the offers of a namespace. Several can be given with `|` between.
- **`itemNs`:** the offers with an item of that namespace.
- **`category`:** the offers in a category or one below it: `games` found those in
  `games/edition/base` too. With `|` between several, an offer in any of them is found.
- **`offerType`:** one type, written as an offer's `offerType` is. Several, with `|` or a comma
  between, found nothing.
- **`tag`:** the offers with a tag, by its `id`. With `|` between several, only the offers that
  have them all are found.
- **`supportedPlatform`:** `Windows`, `Android` and `iOS` found offers; `Mac`, `Win32` and
  `windows` found none. With `|` between several, an offer for any of them is found.
- **`status`:** `SUNSET` found 160 offers that are not found without it, and `ACTIVE|SUNSET` those
  and the rest. `ACTIVE`, and a status that does not exist, found what is found without one.
- **`allowCountries`:** the offers that may be sold in a country. With a comma between several,
  only the offers that may be sold in all of them are found.
- **`onSale`, `freeGame` and `comingSoon`,** booleans: true finds the offers that are so and false
  those that are not. Together the two make the whole.
- **`effectiveDate` and `releaseDate`:** the offers with that date in a range,
  `[2026-01-01,2026-02-01]`, where an end can be a time such as `2026-01-01T00:00:00.000Z` and
  either end can be left out. Anything else is refused with
  `errors.com.epicgames.catalog.invalid_effective_date`, for either.
- **`priceRange`:** the offers whose price now, a sale counted, is in a range, in hundredths:
  `[0,1000]`. `(` and `)` leave an end's own value out, and either end can be left out. Anything
  else is refused with `errors.com.epicgames.catalog.invalid_price_range`.
- **`sortBy`:** `relevancy`, `title`, `currentPrice`, `discountPercentage`, `releaseDate`,
  `pcReleaseDate`, `effectiveDate`, `creationDate`, `lastModifiedDate` and `viewableDate` are
  taken. Any other tried was refused with `errors.com.epicgames.catalog.invalid_sort_by`.
- **`sortDir`:** `ASC` or `DESC`, in either case, and `DESC` when not given. Anything else is
  refused with `errors.com.epicgames.catalog.invalid_sort_dir`.

[validated 2026-12-28]

**Errors.** A search that is refused or fails is a null `searchStore` and an entry in `errors`
whose `path` is `["Catalog","searchStore"]`, in an answer whose own status is 200. For a refusal the
entry's `status` is the catalog service's, and `serviceResponse` holds its error. [validated 2026-12-28] A
search can also take too long: the message is then `CatalogQuery/searchStore: timeout of 2000ms
exceeded` and the entry's `status` 200. It was seen for pages near the 10,000th offer, and the same
page was given when asked for again. [validated 2026-12-28]

An entry in `errors` can also be about one field of one offer found, with the offers all there. It
was seen for `offerMappings`, where a 404 says that the offer has [no store
page](#an-offers-store-pages). [validated 2026-12-29]

## Achievements

Achievements come from the store's GraphQL service, with the store user-agent:

```
POST https://launcher.store.epicgames.com/graphql
Authorization: bearer <access token>
```

The request is a JSON document with the `query` and its `variables`; the answer is a JSON
document with `data`, or `errors`. [validated 2026-12-27]

Epic keeps achievements per namespace (which it also calls a sandbox), and answers for one at a
time. [validated 2026-12-27]

### What one request may hold

One request may hold at most five top-level fields: a sixth is refused with "Allowed number of
queries has been exceeded (max: 5)". [validated 2026-12-27]

Below a top-level field, one field can be asked for many times, each under an alias, which is
how many games or offers are read in one request. Two limits apply: [validated 2026-12-28]

- **Sixty times.** A field asked for 60 times was answered and 61 times was refused, with
  status 400. It was the same for offers and for games' achievements, and whatever was asked of
  each: 61 offers asking only for `id` were refused too.
- **2500 tokens.** A query of exactly 2500 tokens was answered and one of 2501 was refused, with
  status 500. A token is a name, a number or a punctuation mark, so `$s0: String!` is five;
  spaces and commas are none. It is not the length in bytes: a query padded to 32,000 bytes was
  answered.

Both refusals have the same body, which does not say why: `{"errors":[{"message":"Invalid
request","correlationId":"…","stack":null,"status":500}]}`. [validated 2026-12-28]

So how many games fit in a request follows from how much is asked of each. With every field of
a game's achievements, 35 games are 2393 tokens and were answered; 37 were refused.
[validated 2026-12-28]

The variables of a query can be left empty (`{}`), and each alias can have variables of its own.
[validated 2026-12-28]

### What the service says about itself

The service does not describe itself: a query for its schema is refused with status 400. What it
does say, for a query it rejects, is which of the fields asked for do not exist and the type of
each field that holds more fields. The lists below were found that way, by asking for fields by
name, so they hold every field we found and may not hold every field there is.
[validated 2026-12-27]

The service has more top-level fields than this page uses. `Achievement`, `PlayerAchievement`,
`PlayerProfile`, `Wishlist`, `Catalog`, `Library`, `Account` and `Launcher` are the ones found,
and are described on this page; `Playtime` and `Store` do not exist. [validated 2026-12-27]

The client offers everything Epic says about achievements, not only the counts.

### A game's achievements

`Achievement.productAchievementsRecordBySandbox`, given `sandboxId` and `locale`, both strings.
[validated 2026-12-27] It holds:

- **For the game:** `productId`, `sandboxId`, `totalAchievements`, `totalProductXP`, and
  `platinumRarity`, an object whose `percent` is the share of players holding the platinum
  award. [validated 2026-12-27]
- **`achievementSets`:** the sets the achievements are divided into, each with
  `achievementSetId`, `isBase` (true for the base game's set), `totalAchievements` and
  `totalXP`. [validated 2026-12-27]
- **`achievements`:** a list of objects, each holding one `achievement`. An achievement has
  `name` (the identifier), `sandboxId`, `deploymentId`, `achievementSetId`, `isBase`, `hidden`,
  `unlockedDisplayName`, `lockedDisplayName`, `unlockedDescription`, `lockedDescription`,
  `flavorText`, `unlockedIconId`, `lockedIconId`, `unlockedIconLink`, `lockedIconLink`, `XP`,
  `tier` and `rarity`. [validated 2026-12-27]
- **`tier`** has `name`, `hexColor`, `min` and `max`. Seen: `bronze` (0 to 49 XP), `silver` (50
  to 99) and `gold` (100 to 200). Platinum is the award for the whole game, not a tier seen on
  an achievement. [validated 2026-12-27]
- **`rarity`** has `percent`: the share of players who have the achievement.
  [validated 2026-12-27]

A hidden achievement has empty locked texts: its `lockedDisplayName` and `lockedDescription` are
empty strings, and its unlocked texts are given all the same. [validated 2026-12-27]

The texts come in the `locale` asked for: `de` gave German names and descriptions where `en`
gave English. [validated 2026-12-27]

A locale the service does not know gets the English texts, not an error. [validated 2026-12-27]

One request can ask for many games, by naming the field more than once under `Achievement`,
each under an alias. Sixty games' totals and sets came in one answer of 18 kB, in half a second.
With every achievement and all its fields, 35 games came in one answer of 1.4 MB, in two
seconds. [validated 2026-12-28] So the achievements of every game in a library of several
hundred take a handful of requests, not one per game.

A game without achievements is not an error: the answer is 200, with every field of the record
null and `achievementSets` an empty list. Many games have none. [validated 2026-12-27] A sandbox
id that belongs to nothing gets the same answer, so the two cannot be told apart.
[validated 2026-12-27]

### A player's progress

`PlayerAchievement.playerAchievementGameRecordsBySandbox`, given `epicAccountId` and
`sandboxId`, both strings. [validated 2026-12-27] It holds `records`, a list, which had one
record for a game the account had unlocked achievements in. [validated 2026-12-28]

- **A record:** `epicAccountId`, `sandboxId`, `totalUnlocked`, `totalXP`, `achievementSets`,
  `playerAwards` and `playerAchievements`. `totalUnlocked` is the number of achievements
  unlocked and `totalXP` the sum of their XP. [validated 2026-12-28]
- **`achievementSets`:** one per set the game has, also a set the player has unlocked nothing
  in, each with `achievementSetId`, `isBase`, `totalUnlocked` and `totalXP`.
  [validated 2026-12-28]
- **`playerAchievements`:** a list of objects, each holding one `playerAchievement`, which has
  `achievementName`, `achievementSetId`, `isBase`, `unlocked`, `unlockDate`, `progress`, `XP`,
  `epicAccountId` and `sandboxId`. [validated 2026-12-28] `achievementName` is the `name` of the
  achievement in the game's list, and `achievementSetId` and `XP` are the same as there.
  `unlockDate` is a time in UTC with milliseconds, such as `2026-01-02T15:04:05.678Z`.
  [validated 2026-12-28]
- **Only what is unlocked.** The list held the few achievements the player had unlocked, of the
  game's more than a hundred, each with `unlocked` true and `progress` 1. [validated 2026-12-28]
  So the locked ones come from the game's list, not from here. An achievement that is partly
  done has not been seen, so whether one is listed, and what `progress` holds for it, is not
  known.
- **`playerAwards`:** an empty list for a player who had unlocked a few of a game's
  achievements. [validated 2026-12-28] The service accepts `awardType`, `unlockedDateTime`,
  `achievementSetId`, `epicAccountId` and `sandboxId` on an award; none has been seen.

The record held the achievements within ten minutes of their being unlocked.
[validated 2026-12-28]

A record can hold nothing: one game's record had `totalUnlocked` 0, an empty
`playerAchievements` and its one set with zeros. [validated 2026-12-28] So a record does not
mean an achievement.

One request can ask for many games, by naming `playerAchievementGameRecordsBySandbox` more than
once under `PlayerAchievement`, each under an alias. Fifty games a request were answered, each
in under a second, so a library of about 500 games took ten requests. [validated 2026-12-28] Few
of the games had a record. With every field listed above asked of each, 50 games are 2863
tokens and were refused; 41 at a time, 2350 tokens, were answered. [validated 2026-12-28]

Where the player has no record, `records` is null and the answer is 200 with no error.
[validated 2026-12-27] That was also the answer for a game that has achievements and that the
account had played for hours. So a null `records` does not say the game was never played.

The query is answered without a sign-in as well, and for an account id that belongs to nobody,
in both cases with a null `records`. [validated 2026-12-27] Without a sign-in `records` is null
also for an account and game that have a record. [validated 2026-12-28]

This query gives a record only to the player it belongs to. A second account, signed in, asked
for a record that exists and got a null `records`, with status 200 and no error, both before and
after the owner made the profile public. [validated 2026-12-28] So here a refusal cannot be told
from a player who has no record. Another player's record is read through the profile, below.

### Another player's progress

A player chooses who may see their achievements: Epic's store has a privacy level for it, with
Public as one of the choices. The record of a player whose level is Public is read with
`PlayerProfile.playerProfile`, given `epicAccountId`, a string, and on it `productAchievements`,
given `productId`, a string: the `productId` that [the game's
achievements](#a-games-achievements) carry, not the sandbox id. [validated 2026-12-28]

`productAchievements` is one of two kinds of answer, told apart by `__typename`:

- **`PlayerProductAchievementsResponseSuccess`:** has `data`, the record. It took every field of
  a record above, sets, awards and achievements included, and held the same values.
- **`ServiceError`:** has `message`, which says why in words only: `Request failed with status
  code 403` when the player does not let the asker see the record, and `Request failed with
  status code 404` when the player has no record in that game. So here, unlike in the query
  above, hidden and absent can be told apart, though only by reading the message. The answer as
  a whole is still status 200 with no `errors`. Asking without a `productId` gave this kind too.
  An empty string as `productId` gave neither: an entry in `errors` saying "Cannot return null
  for non-nullable field PlayerGameAchievements.epicAccountId".

[validated 2026-12-28]

The record of a Public profile was given to another signed-in account and to nobody signed in
alike. With the level at Friends, both got the 403 kind; the owner still got the record.
[validated 2026-12-28] Once the second account had become the owner's friend on Epic, it got the
record at the level Friends, while nobody signed in still got the 403 kind.
[validated 2026-12-28] A friend still gets a null `records` from the query above: that one
answers the owner only. [validated 2026-12-28]

With the level at Only Me, the owner still got the record, and nobody else got anything of the
profile: a friend and nobody signed in alike got a null `playerProfile` and an entry in `errors`
with `status` 403, whose `path` is `["PlayerProfile","playerProfile"]`, whose `message` ends
`Request failed with status code 403` and whose `serviceResponse` is a JSON document in a string
with a `message` saying the asker does not have access to that account's profile. The answer's
own status is 200. So at this level the refusal is of the profile, not of `productAchievements`
within it. [validated 2026-12-28]

The profile itself has `epicAccountId`, `displayName`, `avatar` (`small`, `medium` and `large`,
each the address of an image) and `privacy`, which has `accessLevel`. The name and avatar were
given to another account at every level but Only Me, where a friend asking for them alone was
refused the profile as above. `accessLevel` is given to the owner only: `privacy` was null when
anyone else asked. The values seen are `PUBLIC`, `FRIENDS`, `FRIENDS_OF_FRIENDS`, the last being
what a new account has, and `PRIVATE`, which is the level Only Me. [validated 2026-12-28]

An account id that belongs to nobody gets a null `playerProfile` and an entry in `errors` with
`status` 404, in an answer whose own status is 200. [validated 2026-12-28] A string that is no
account id, or an empty one, gets the same. [validated 2026-12-28]

A part of the profile that fails does not fail the rest. Asked for the profile and, with an
empty `productId`, for `productAchievements` in one query, the store gave the name, avatar and
privacy, a null `productAchievements`, and an entry in `errors` whose `path` led into it.
[validated 2026-12-28] What failed there was one field inside the record, and it was the whole of
`productAchievements` that came back null. [validated 2026-12-28] Whether every field of a record
takes the whole with it, and whether the avatar or the privacy can fail on its own, is not known.

## Hours played

Epic keeps how long an account has played each game, and the library service gives it for the
whole account in one call:

```
GET https://library-service.live.use1a.on.epicgames.com/library/api/public/playtime/account/<account id>/all
```

The answer is a JSON list with one record per game played: `accountId`, `artifactId` and
`totalTime`. `artifactId` is the game's `appName` in the library. [validated 2026-12-27] Only
games that have been played are listed, a handful for a library of several hundred things.
[validated 2026-12-27] `totalTime` is in seconds: a session of a few minutes gave a few hundred,
and the larger numbers fit the hours the player remembers. [validated 2026-12-28] It was not
checked against a stopwatch.

Only play started from Epic's launcher is counted:

- A game played through another launcher got its achievements into the player's record at once,
  but no playing time, neither 18 minutes after nor five hours after. [validated 2026-12-28]
- The same game, then played for a few minutes from Epic's own launcher on the same machine, had
  a record shortly after. [validated 2026-12-28]
- Games played on Android had achievement records and no playing time, months later.
  [validated 2026-12-28]

So `totalTime` is not all the time the player has played, and the games with playing time need
not be the games with an achievement record: on the account looked at, the two did not overlap
at all. [validated 2026-12-28]

## The wishlist

The store keeps a wishlist per account, read from the store's GraphQL service with the player's
sign-in: `Wishlist.wishlistItems`, which takes no arguments and answers for the account that is
signed in. It holds `elements`, a list. [validated 2026-12-27] An account with nothing on its
wishlist gets an empty list. [validated 2026-12-27]

An element is one offer the player has put on the wishlist. It has `id`, the element's own id;
`offerId` and `namespace`, which name the offer; `created` and `updated`, times in UTC with
milliseconds; `order` and `isFirstTime`; and `offer`, the offer itself. [validated 2026-12-28]

`order` and `isFirstTime` were null on every element seen, with one offer on the wishlist and
with two: putting a second offer on the wishlist fills in neither. With two, the one put on
last came first in `elements`. [validated 2026-12-28]

`offer` is the store's own kind of offer, the same as
[`Catalog.catalogOffer`](#prices-from-the-store) gives, so the fields listed there can be asked
for here, the price among them. [validated 2026-12-28]

A `country` Epic does not know, such as `ZZ` or a lower-case `dk`, gets a null `price` and no
error. An empty string gave this account the prices it got for `DK`. [validated 2026-12-28]

Without a sign-in, `wishlistItems` is null and `errors` has an entry with `status` 500 whose
`path` is `["Wishlist","wishlistItems"]`: nothing came. [validated 2026-12-28] How the store
answers when it fails for one entry's offer is not known. For a record's `catalogItem` in
[the library](#library-items-from-the-store) it gives null and an entry in `errors`. Nor is it known
how it answers here for an offer without [a store page](#an-offers-store-pages).

### Finding a player's account id

The profile is asked for by account id. The account service gives the id for a display name:

```
GET https://account-public-service-prod03.ol.epicgames.com/account/api/public/account/displayName/<display name>
```

The answer has `id`, `displayName` and `externalAuths`, an object that was empty each time.
[validated 2026-12-28] Without a sign-in it answers 401 with
`errors.com.epicgames.common.authentication.authentication_failed` (numeric 1032), as the other
account calls do. [validated 2026-12-28] A name nobody has is answered 404 with
`errors.com.epicgames.account.account_not_found` (numeric 18007), and `messageVars` holds the
name. [validated 2026-12-28]

### What the store says about an account

`Account.myAccount` gives the signed-in player's account: `id`, `displayName`, `email`,
`country`, `name`, `lastName`, `preferredLanguage`, `tfaEnabled`, `emailVerified` and
`externalAuths`, the accounts at other companies linked to it, each with `type`,
`externalAuthId`, `externalAuthIdType`, `accountId`, `externalDisplayName` and `authIds` (`id`,
`type`). [validated 2026-12-28]

`Account.accounts`, given `accountIds`, a list of strings, gives the same kind of record for any
account, to another player and to nobody signed in alike, but with only `id` and `displayName`
filled: the other fields were null and `externalAuths` was empty. [validated 2026-12-28] So it
turns an account id into a display name without a sign-in.

An id that belongs to nobody, a string that is no account id, an empty one and a null are each
left out of the list, without an error, and the accounts that exist are given. When none exists
the list is empty. Of 1001 ids in one request, the one that existed was given.
[validated 2026-12-28]

Without a sign-in, `myAccount` is not an error: it is a record with every field null and
`externalAuths` empty. [validated 2026-12-28] How the store answers when it fails for part of
`myAccount`, or for some of the `accounts`, is not known: no entry in `errors` has been
about either.

## A new account, and somebody else's account

An account that owns nothing gets empty answers, not errors, all with status 200: `[]` from
launcher assets and from entitlements, `{"records":[],"responseMetadata":{"stateToken":…}}` with
no `nextCursor` from library items, `[]` from hours played, an empty `elements` in the wishlist
and a null `records` for achievements. [validated 2026-12-28]

Asking for another account's entitlements or hours played, by putting its id in the address, is
refused with status 403 and `errors.com.epicgames.common.missing_permission` (numeric 1023). The
message names the permission that is missing, and `messageVars` holds it too.
[validated 2026-12-28]

## Rate limits

Epic publishes no limits. What is said about them, none of which the prototype has seen:

- A limited request is answered **429**.
- Epic's own services may instead answer with the error code
  `errors.com.epicgames.common.throttled`, whose message says how many seconds to wait.
- The GraphQL host sits behind a separate limit, applied before Epic's service sees the request.
  It has been reached after about 180 achievement requests in a row, and about 25 in a row has
  been safe.
- The launcher assets and catalog services have both answered 429 to bursts.

What was seen, with requests sent one after another, each when the one before was answered, from
one sign-in and one address: [validated 2026-12-27]

- The catalog answered 545 requests a second apart, then 400 at about three a second, then 600
  with no pause at all (about eight a second), all without a 429.
- The GraphQL service answered 400 achievement requests at about one a second, then 300 at one
  every four seconds, all without a 429. So the limit after about 180 requests in a row, above,
  did not show this way.

No 429 has been seen yet, so what one carries and how long a limit lasts are still [not yet
known](#not-yet-known). Requests sent several at a time have not been tried.

The client still has to do something when a limit comes, so this is the one place it acts on a
statement that is not validated: it takes a 429 for a limit, waits as long as a `Retry-After`
header says, or a time of its own when there is none, and asks again. It gives the `throttled`
error code no meaning: an answer carrying it is returned to the caller as any other error.
`docs/adr/0002-rate-limits-before-seeing-one.md` says why.

## What has changed before

These services have changed about once a year in ways that broke clients:

- **December 2021:** the GraphQL service began to need its own user-agent.
- **September 2022:** a store user-agent newer than `14.0.8` got a captcha page, not an answer.
- **November 2023:** the catalog began answering 403 for items in a `PRIVATE` sandbox.
- **December 2023:** the web login began to need the launcher's user-agent.
- **December 2024 onward:** sign-ins refused with `corrective_action_required` until the player
  accepts a new EULA or privacy policy.
- **October 2025:** the GraphQL service moved host, to `launcher.store.epicgames.com`.
- **October 2026 onward:** achievement requests rate-limited as described above.

So the client should fail in a way that says which service answered what, and a caller should be
able to tell "Epic changed" from "the player must sign in again".

## Not yet known

What is still open, by what it would take to settle it.

**Time.** The prototype can settle these by waiting:

- **How long an older access token of a session works.** One whose session's time had been
  moved worked past the `expires_at` it came with and was refused before the later time; when
  it ended in the 23 hours between was not seen. It takes a session whose refresh token has
  been used again, and asking with the older token now and then after its own time.
- **When the check repeats an answer.** Whether it keeps one answer for each session or for
  each token, for how long, and whether only a token past the `expires_at` it came with is
  answered with another token.
- **How long a refresh token that has been renewed from works.** Whether it ends at some point
  before its own expiry. It had not after 23 hours 25 minutes.

**The player.** These need the player to do something at Epic first:

- **Getting an authorization code.** The address was used by hand, in a browser, and gave
  working codes; the prototype has not seen its answer, nor how long a code lasts.
- **The wishlist.** What `order` and `isFirstTime` hold when they are not null, and what makes
  them so. The store's site was not seen to offer the player a way to put the wishlist in an
  order, so nothing the player can do there is known to fill them in. And how an offer without a
  store page is answered for here: that needs such an offer on the wishlist.

**Another account.** These need an account, or things on one, that the prototype did not have:

- **Unusual library records.** `ue`, `PRIVATE` and records without an `appName`.
- **A PRIVATE id.** That the catalog answers 403 for an item in a `PRIVATE` sandbox, and what
  `bulk/items` answers when one of several ids is in one.
- **A player's achievement record.** What a partly done achievement and an award look like.
- **Friends.** Whether a friend of a friend is given the record at the level that names them.
- **`corrective_action_required`.** What the refusal looks like, for an account Epic wants
  something of.
- **Another client id.** That a sign-in can only be renewed with the id and secret it was made
  with.

**A rate limit.** No 429 has been seen, and looking for one means sending requests several at a
time until Epic limits the account, for a time nobody knows:

- **Limits in numbers.** Where the limits are for requests sent several at a time, what Epic
  sends with a 429 (a `Retry-After`?), and how long a limit lasts.

**A failure at Epic.** These need Epic to fail, which it does not do on demand:

- **Part of an account or a wishlist.** How the store answers when it fails for part of
  `myAccount`, for some of the `accounts`, for one wishlist entry's offer, or for a profile's
  avatar or privacy.

**Asking for each.** Open for as long as anyone cares to guess:

- **Arguments of a search without a known effect.** `searchStore` takes `itemId`, `gamePlatform`,
  `merchantGroup`, `gameType` and `gameMode`, strings, `discountPercentage`, a whole number, and
  `prePurchase`, a boolean, and with every value tried it found what it finds without them. It
  takes `storeId`, a string, too, and found nothing with every value tried. Other arguments may
  exist.
- **An empty country for `Catalog.catalogOffer`.** What its `price` holds when `country` is an
  empty string. On [the wishlist](#the-wishlist) an empty string gave an account the prices it
  got for `DK`, but the wishlist needs a sign-in and `Catalog.catalogOffer` does not.
- **Which user-agents the GraphQL service accepts.** Every one it answered with JSON had
  "epicgames" in it, but few were tried. Nor is it known whether a sign-in changes what a
  browser's user-agent gets.
- **Every GraphQL field.** The GraphQL service does not list its fields, so what the achievement
  queries, `Catalog.catalogOffer` and the fields `Launcher`, `Library` and `Account` hold beyond
  the fields found can only be found by asking for each. The other services send whole documents,
  and every field in every answer kept from them is on this page. [validated 2026-12-28]
