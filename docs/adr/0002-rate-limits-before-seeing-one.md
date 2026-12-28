# The client handles a rate limit it has never seen

`AGENTS.md` says the client relies only on statements the prototype has seen Epic confirm. Rate
limits are the one exception: the client takes a 429 for a limit, waits as long as a
`Retry-After` header says, or 5 seconds doubling up to a minute when there is none, and asks
again, for as long as `WithRateLimitPatience` and the `context` allow. None of that has been seen
at Epic.

The prototype sent some 1,500 catalog requests at up to eight a second and 700 achievement
requests, and was never limited. A heavier round, with requests sent several at a time to provoke a limit, was decided
against. Leaving the handling out until a limit shows
would mean the first caller to meet one loses a sync and learns nothing from the error. So the
client does what HTTP says a 429 and a `Retry-After` mean, and no more than that.

## Considered options

- **Also treat Epic's `errors.com.epicgames.common.throttled` error code as a limit**, waiting
  the seconds its message is said to give. Rejected: that is a claim about Epic alone, with
  nothing but hearsay behind it, and acting on it would mean parsing a message nobody has seen.
  An answer carrying the code reaches the caller as any other `*Error`, with the code in it.
- **No handling until a limit has been seen.** Rejected for the reason above.

## Consequences

When a limit is first seen, correct the description, mark it validated, and change the client to
match: the exception ends there. `RateLimitError` carries the answer Epic sent, so a caller who
meets a limit can report what it looked like.
