# Releasing pgtestdb

pgtestdb uses a multi-module repository layout: the root module (`github.com/peterldowns/pgtestdb`) and each migrator submodule under `migrators/*/` are versioned and tagged together.

## Release Workflow

Releases follow a two-step workflow:

1. **Prepare the release on a branch:**
   ```sh
   mise run //:release-prepare <version>
   ```
   (For example, `mise run //:release-prepare v0.1.2`.) This updates `VERSION`, the version badge in `README.md`, the `github.com/peterldowns/pgtestdb` requirement in each `migrators/*/go.mod`, and inserts a `CHANGELOG.md` stub with a `TODO` placeholder. It also runs `tidy` and `check`, and requires a clean git working tree unless `--allow-dirty` is passed.

2. **Update `CHANGELOG.md`:**
   Replace the generated `TODO` stub with breaking changes, new features, bug fixes, and notable dependency updates for the new version. A guard in `mise run //:release-publish` blocks releasing if the `TODO` remains.

3. **Open a PR and wait for CI:**
   Commit the changes, open a pull request, and wait for all CI checks (tests and linting) to pass.

4. **Merge the PR to `main`.**

5. **Publish the release from `main`:**
   ```sh
   git checkout main && git pull --ff-only
   mise run //:release-publish -- --dry-run
   mise run //:release-publish
   ```
   This tags the root module (`<version>`) and every migrator submodule (`migrators/<name>/<version>`), pushes the tags, and warms `proxy.golang.org` for all modules.

## Why Single-Commit Tagging Works

Each migrator's `go.mod` contains a `require` on `github.com/peterldowns/pgtestdb <version>` alongside a local `replace github.com/peterldowns/pgtestdb => ../../` directive:

- **During local development and CI**, Go uses the `replace` directive (and `go.work`), so tests always run against the local checkout.
- **When consumed externally via `go get`**, Go ignores `replace` directives in non-main modules and resolves the `require` version from `proxy.golang.org`.

Because the root tag and all migrator tags point to the exact same commit, the version referenced by each migrator's `require` line already exists at that tag. No two-commit dance or temporary version bump is needed.

## Fresh Postgres Testing

To verify tests against a clean, empty Postgres instance before releasing:

```sh
mise run //:test-fresh
```

This avoids false positives from cached template databases left over from earlier test runs.

## Adding a New Migrator

1. Create a new directory under `migrators/<name>/` with:
   - `go.mod` (referencing `github.com/peterldowns/pgtestdb` at the current `VERSION`, matching the root `go.mod` `go` directive, plus `replace github.com/peterldowns/pgtestdb => ../../`)
   - Implementation of `pgtestdb.Migrator` and unit/integration tests
   - `README.md` with usage instructions
2. Add `./migrators/<name>` to `go.work`.
3. Add the new migrator to the list of supported migration frameworks in `README.md`.
4. No manual `.mise/config.toml` edits are needed: migrators are auto-discovered from `migrators/*/go.mod`.
5. Run `mise run //:release-check`, `mise run //:test-all`, `mise run //:lint-all`, and `./scripts/release_test.sh` (or `mise run //:release-test`) to verify everything passes.

## Recovery & Troubleshooting

- **Never delete or force-push a tag after `sum.golang.org` has indexed it.**
  The Go checksum database (`sum.golang.org`) is append-only and immutable. Once a tag is fetched through `proxy.golang.org`, retagging it with different contents will cause checksum mismatch errors for every downstream user. If a released version has a problem, fix it on `main` and cut a new patch version (e.g., `v0.1.3`).
- **Tag pushed before `main` was updated or wrong commit tagged (not yet indexed):**
  If a tag has not been requested from `proxy.golang.org` or recorded in `sum.golang.org`, you can delete it locally and remotely (`git tag -d <tag> && git push origin :refs/tags/<tag>`), fix the issue, and re-run `mise run //:release-publish`.
- **`proxy.golang.org` returns 404 or stale data:**
  GitHub tags can take a moment to propagate. Wait briefly and re-run `mise run //:release-goproxy` (which warms `proxy.golang.org` via `curl`, querying the root module first and then each migrator module).
