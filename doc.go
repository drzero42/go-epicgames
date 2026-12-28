// Package epicgames is a client for the Epic Games services that hold a
// player's library: signing in, listing what an account owns, and reading
// catalog details, offers, prices, achievements, hours played and the
// wishlist.
//
// It is unofficial and the services are not a public API.
// docs/epic-games-services.md describes how they behave, and the client is
// written from that description.
//
// # Using it
//
// The caller supplies the HTTP client and holds the sign-in. A [Client] keeps
// no sign-in and writes nothing to disk:
//
//	c, err := epicgames.New(httpClient)
//	signIn, err := c.SignIn(ctx, code) // store signIn
//
//	signIn, renewed, err := c.Fresh(ctx, signIn)
//	if renewed {
//		// store signIn before going on
//	}
//	records, err := c.Library(ctx, signIn, epicgames.LibraryParams{})
//
// Every call takes the sign-in to use. The calls Epic answers without one
// say so and take the zero [SignIn]; any other call given it fails without
// asking Epic. No call renews a sign-in on its own: [Client.Fresh] does, and
// the caller calls it before a sync.
//
// # Epic's data
//
// The client gives Epic's data Go names and types and leaves it otherwise as
// Epic gave it: it does not filter, merge or interpret. Records read from
// Epic's REST services also carry the JSON Epic sent, in a Raw field, for the
// fields this package has no name for.
//
// A call that makes several requests returns what it fetched together with
// the error when something fails. Where Epic fails for only some of the
// things asked for, the answer leaves those out and holds the rest: a key
// that is present is something Epic answered, also when its value is nil.
//
// # Errors
//
// A failure Epic answered with is an [*Error]; a request that never got an
// answer is an [*UnreachableError]; a rate limit the client could not wait
// out is a [*RateLimitError]. All can be tested with [errors.Is] against the
// Err constants of this package.
package epicgames
