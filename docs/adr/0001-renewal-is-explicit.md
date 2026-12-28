# Renewing a sign-in is something the caller does, not something a call does

A call never renews the sign-in it was given. The caller renews before a sync, with `Fresh`,
and stores the new sign-in before going on; a call that Epic answers 401 in the middle of a sync
fails with an error that is `ErrUnauthorized`, and the caller decides what to do.

The other way, every call renewing on a 401 and trying again, would hide an expired token from
the caller. We chose against it because a renewed sign-in replaces the old one whole and must be
stored before it is used, and the client keeps no state: a call that renewed on its own would
have to hand a new sign-in back from every call, and a caller that missed it once would go on
with a sign-in it never stored. An access token lasts 36 hours and `Fresh` renews one that is
within 30 minutes of running out (`WithFreshMargin`), so a sync that starts with `Fresh` does not
meet an expired token unless it runs for longer than that margin.

## Consequences

A sync longer than the margin can fail part-way with `ErrUnauthorized`. The caller calls `Fresh`
again and goes on; the calls return what they fetched before the failure.
