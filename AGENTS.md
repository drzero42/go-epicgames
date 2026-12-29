# AGENTS.md

go-epicgames is a Go library for reading a player's Epic Games account: what they own, their
achievements, hours played and wishlist, and the store's catalog and prices. This file calls
the library's code the client. It is unofficial, and Epic's services are not a public API. What
it should do first is in issue #1.

## Order of work

1. **The description.** `docs/epic-games-services.md` says how Epic's services work. The client
   is written from it and from nothing else.
2. **The prototype.** A throwaway program under `prototype/` that calls Epic and checks the
   description, statement by statement. A statement Epic confirms is marked
   `[validated YYYY-MM-DD]`; one Epic contradicts is corrected, then marked.
3. **The client.** It relies only on validated statements. When Epic turns out to behave
   differently, correct the description first, then the code. The one exception is rate limits,
   which the prototype never met: the client waits on a 429 and honours `Retry-After`, and acts
   on nothing else that is said about limits (`docs/adr/0002-rate-limits-before-seeing-one.md`).

Decisions a later reader would otherwise ask about are recorded under `docs/adr/`.

The prototype is deleted once the description is validated. The client never imports it and
no code is carried over from it.

## The description and the code are ours

- The description states how Epic behaves in our own words. What backs a statement is that
  the prototype has seen Epic do it, so statements carry validation marks, not references.
- The code is written from the description. Nothing is ported or adapted from another client,
  including request bodies and GraphQL query text: write each query ourselves, for the fields
  the call returns.

## Design rules

- **Epic's data as Epic gives it.** The client gives Epic's data Go names and types. It does
  not filter, merge or reinterpret it: what to make of the data is the caller's.
- **The client covers what Epic offers, and the caller chooses.** Nothing Epic can tell us is
  left out of the client because nobody has asked for it yet. A call fetches and returns
  what the caller asked for and no more: a caller that wants only achievement counts neither
  pays for nor receives every achievement's texts and icons. Where more information costs
  more requests to Epic, it is a separate call or an explicit choice, never something a
  broader call does on its own.
- **The caller chooses language, country and platform.** None is fixed in the code.
- **The launcher identity can be replaced.** The client id, secret and user-agents in the
  description are defaults a caller can override, so a caller can ride out a change at Epic
  without waiting for a release.
- **No state between calls.** No files, no database, no package-level variables. The caller
  passes the sign-in in; when a call renews it, the caller gets the new one back and stores it.
  Only the calls made for renewing do (`docs/adr/0001-renewal-is-explicit.md`).
- **The caller supplies the `*http.Client`.** The client adds no transport of its own and
  writes to no global logger.
- **The client paces, the caller budgets.** How fast Epic may be called, and waiting when Epic
  says to try again later, is the client's. How long to keep trying is the caller's, through
  the `context` and options. A refused sign-in and a rate limit reach the caller as typed
  errors it can test with `errors.Is` or `errors.As`.
- **Connections are reused.** One sync makes all its calls through the same HTTP client, so a
  large library does not mean a name lookup per request.
- **A cache only if the prototype shows it is needed.** If it is: optional, one item per key,
  stored by the caller behind a small interface, holding values only this client reads. The
  client decides when an item is out of date.
- **No caller in the code.** Nothing is imported from, named after or shaped for one caller.
- **Scope.** Reading what Epic holds about a player and about the games in its store: what the
  player owns, their account, hours played, wishlist and achievements; what another player lets
  others see of theirs; catalog details, offers and prices; and whatever else of that kind the
  description shows can be read. Reading only: the client changes nothing at Epic. Not
  installing, launching or updating games.
- **Go version.** `go.mod` names the oldest Go release still supported, not the newest.
- **Versions.** `v0.x` tags, free to change the interface, until the interface has proved
  itself in use.

## Working here

| Task | Command |
|---|---|
| Build | `go build ./...` |
| Test | `go test ./...` |
| One test | `go test -run TestName -v ./...` |
| Lint | `golangci-lint run` |

`devenv shell` gives the tools (Go, golangci-lint, jq). Launch Claude Code from inside it:
without them on `PATH` the hooks silently do nothing.

- **Each edit** (`.claude/hooks/post-edit.sh`): `gofmt` and `golangci-lint` on the Go package.
  Fix what it reports.
- **Turn end** (`.claude/hooks/stop-check.sh`): `go build` and `go vet` when Go files changed.
- **`git push`** (devenv pre-push): lint and the tests. This is the hard gate.
- **CI** runs the tests with the race detector, on the oldest supported Go and the newest, the linter and
  `govulncheck`. `CI Gate` is the required check: keep it green and reporting when editing
  `.github/workflows/test.yaml`.

Every change lands through a pull request, squash-merged, and only when the user says to
merge. The PR title becomes the commit, so write it as a Conventional Commit: release-please
cuts releases from them (`feat:` and `fix:` release; `chore:`, `docs:`, `ci:`, `refactor:` and
`test:` do not). Before `v1` a breaking change (`feat!:`) raises the minor version.

Cutting a release, its hand-written summary, overrides, 1.0.0: `docs/agents/releasing.md`. Read it
before touching the release PR.

## Secrets

A sign-in is a secret. The prototype reads and writes sign-ins only under `.local/`, which is
ignored by git. Never paste a token, an authorization code or an account id into a file that
is committed, an issue or a commit message.

The client id and secret in the description are not a player's secret: they identify Epic's
own launcher, and signing in needs them.

## Tests

Test against an `httptest` server that answers as the description says Epic does. No test
calls Epic.

## Agent skills

### Issue tracker

Issues live in GitHub Issues on `drzero42/go-epicgames`, through the `gh` CLI. See
`docs/agents/issue-tracker.md`.

### Triage labels

The five default triage labels, each named after its role. See `docs/agents/triage-labels.md`.

### Domain docs

Single-context: one `GLOSSARY.md` at the repo root and ADRs under `docs/adr/`. See
`docs/agents/domain.md`.
