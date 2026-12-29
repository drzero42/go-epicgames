# Releasing

[release-please](https://github.com/googleapis/release-please) cuts releases from the Conventional Commits on `main`. It keeps one release PR open, titled `chore(main): release X.Y.Z`, on the branch `release-please--branches--main`. Merging that PR is the release: it creates the tag `vX.Y.Z` and the GitHub Release. There is nothing to build.

## How a PR becomes a commit

PRs are squash-merged, and every commit on `main` is exactly `<PR title> (#N)` with no body. The **PR title** is what release-please parses; the PR description never reaches the commit. The only way to give release-please more than the title is an override block in the description (see [Overrides](#overrides)). The `PR Commit Message` workflow parses the message release-please will use. It fails a PR whose title has no Conventional Commit type (unless an override block replaces it), and one that has a `Release-As:` or `BREAKING CHANGE:` line outside an override block.

| Prefix | Effect before 1.0 |
|---|---|
| `feat: …` | minor bump |
| `fix: …` | patch bump |
| `feat!: …`, `fix!: …` (or a `BREAKING CHANGE:` footer inside an override block) | minor bump |
| `chore:`, `ci:`, `docs:`, `refactor:`, `test:` | no release |

## Release notes

release-please writes the GitHub Release and `CHANGELOG.md` from GitHub's generated release notes (`"changelog-type": "github"`): one list of every merged **PR title** with its author, `docs:` and `refactor:` included, plus a "New Contributors" section. An override block's wording does not reach the notes: to reword an entry, edit the merged PR's title before the release.

Each release also starts with a **summary** written by hand when it is cut. At merge, release-please copies the GitHub Release text from the release PR's description, not from `CHANGELOG.md`, so the summary goes into both, by hand. release-please rebuilds the release PR, description and branch, when a push to `main` changes the release, which drops those edits: they are the last thing done before the merge.

## Cutting a release

1. Find the open release PR. There is none until a `feat:` or `fix:` has landed on `main` since the last release.
2. Review its version and its `CHANGELOG.md` diff. Fix a badly worded entry by editing the merged PR's title, then run the `Release Please` workflow by hand.
3. Read every PR merged since the last release (listed in the release PR): its title and description, and the issues it closes, with their comments. Look for changes a caller must act on, whether or not the title has a `!`.
4. Draft the summary for someone whose program uses the library:
   - `### Summary` opens with a couple of plain paragraphs, no bullets, on what the release is about. They are not another way of listing the changes.
   - Then `*` bullets of a line or two for what is worth knowing: new calls, new error kinds, behaviour that changed. Refactoring, internal work and small fixes nobody will notice share one closing bullet with no details.
   - `### Upgrading` follows when a caller has something to do or to check: a name or signature that changed, an error that now matches more or less than it did, a raised Go version in `go.mod`. Leave it out otherwise.
5. Show the draft to the user and wait for their approval before adding it anywhere.
6. As the last thing before merging, add the approved summary to the release PR, directly under the `## X.Y.Z (date)` heading, in both places: `CHANGELOG.md`, committed to `release-please--branches--main`, and the PR description.
7. Merge the release PR, once the user has said to and the checks on that commit are green. If anything is merged to `main` first, check that the summary is still in both places, and add it again if not.
8. Check that the tag `vX.Y.Z` exists and that the GitHub Release starts with the summary.

## Overrides

To force the next release to a specific version, put an override block in the **PR description** before squash-merging, holding the full commit message: title line, blank line, `Release-As: X.Y.Z`:

```
BEGIN_COMMIT_OVERRIDE
fix: <the PR title>

Release-As: X.Y.Z
END_COMMIT_OVERRIDE
```

A bare `Release-As:` line in the description does nothing and fails the `PR Commit Message` check. Write the start token in a PR description only when an override is meant: release-please splits on it even in prose or backticks. `main` changes only through pull requests, so an override always travels through one.

To skip a release, leave the release PR open: the change goes out with the next one.

## Promoting to 1.0.0

Before 1.0 a breaking change raises the minor version (`bump-minor-pre-major`), so nothing reaches 1.0.0 by itself. When the interface has proved itself in use, release 1.0.0 with an override block holding `Release-As: 1.0.0`.
