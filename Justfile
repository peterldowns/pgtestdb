# This Justfile contains rules/targets/scripts/commands that are used when
# developing. Unlike a Makefile, running `just <cmd>` will always invoke
# that command. For more information, see https://github.com/casey/just
#
#
# this setting will allow passing arguments through to tasks, see the docs here
# https://just.systems/man/en/chapter_24.html#positional-arguments
set positional-arguments

# print all available commands by default
default:
  just --list

# test pgtestdb
test *args='./...':
  go test -race "$@"

# test pgtestdb + migrators
test-all *args='':
  #!/usr/bin/env bash
  go test -race github.com/peterldowns/pgtestdb/... "$@"

# lint pgtestdb
lint *args:
  golangci-lint run --fix --config .golangci.yaml "$@"

# lint pgtestdb + migrators
lint-all:
  golangci-lint run --fix --config .golangci.yaml ./ ./migrators/*/

# lint nix files
lint-nix:
  find . -name '*.nix' | xargs nixpkgs-fmt

# tidy all go.mod files and sync go.work
tidy:
  ./scripts/release.sh tidy

# validate VERSION, go.mod files, go.work, and README badge
release-check:
  ./scripts/release.sh check

# update VERSION, README badge, and migrator go.mod requirements
release-prepare version:
  ./scripts/release.sh prepare "$@"

# create annotated tags, atomically push, and warm proxy.golang.org
release-publish *args:
  ./scripts/release.sh publish "$@"

# warm proxy.golang.org for root and migrator modules
release-goproxy *args:
  ./scripts/release.sh goproxy "$@"

# recreate testdb (wiping tmpfs cached template DBs) and run uncached tests
test-fresh *args='':
  #!/usr/bin/env bash
  set -euo pipefail
  docker compose up -d --force-recreate testdb
  for i in $(seq 1 30); do
    if docker compose exec -T testdb pg_isready -U postgres >/dev/null 2>&1; then
      break
    fi
    if [ "$i" -eq 30 ]; then
      echo "error: testdb did not become ready in time" >&2
      exit 1
    fi
    sleep 0.5
  done
  just test-all -count=1 "$@"
