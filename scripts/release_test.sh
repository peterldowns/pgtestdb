#!/usr/bin/env bash
# Self-contained test suite for scripts/release.sh (Bash 3.2+ compatible).

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
RELEASE_SCRIPT="${SCRIPT_DIR}/release.sh"
TMP_ROOT="${TMPDIR:-/tmp}"
TMP_BASE="$(mktemp -d "${TMP_ROOT%/}/pgtestdb-release-test.XXXXXX")"
trap 'rm -rf "$TMP_BASE"' EXIT

PASS_COUNT=0
FAIL_COUNT=0

pass() {
	PASS_COUNT=$((PASS_COUNT + 1))
	printf 'PASS: %s\n' "$1"
}

fail() {
	FAIL_COUNT=$((FAIL_COUNT + 1))
	printf 'FAIL: %s\n' "$1" >&2
	if [ "$#" -ge 2 ]; then
		printf '      %s\n' "$2" >&2
	fi
}

assert_eq() {
	local name="$1"
	local expected="$2"
	local actual="$3"
	if [ "$expected" = "$actual" ]; then
		pass "$name"
	else
		fail "$name" "expected: $(printf '%q' "$expected") | actual: $(printf '%q' "$actual")"
	fi
}

assert_contains() {
	local name="$1"
	local haystack="$2"
	local needle="$3"
	if printf '%s\n' "$haystack" | grep -Fq -- "$needle"; then
		pass "$name"
	else
		fail "$name" "expected output to contain: ${needle} | got: ${haystack}"
	fi
}

assert_not_contains() {
	local name="$1"
	local haystack="$2"
	local needle="$3"
	if printf '%s\n' "$haystack" | grep -Fq -- "$needle"; then
		fail "$name" "expected output NOT to contain: ${needle} | got: ${haystack}"
	else
		pass "$name"
	fi
}

assert_fails() {
	local name="$1"
	local expected_substr="$2"
	shift 2
	local out
	if out="$("$@" 2>&1)"; then
		fail "$name" "expected non-zero exit, got 0 (output: ${out})"
		return
	fi
	if [ -n "$expected_substr" ] && ! printf '%s\n' "$out" | grep -Fq -- "$expected_substr"; then
		fail "$name" "expected error containing '${expected_substr}', got: ${out}"
		return
	fi
	pass "$name"
}

# Create a minimal realistic pgtestdb-like fixture repo (with optional git + bare remote).
# Prints fixture directory path.
create_fixture() {
	local name="$1"
	local dir="${TMP_BASE}/${name}"
	mkdir -p "${dir}/scripts" "${dir}/migrators/alpha" "${dir}/migrators/beta" "${dir}/migrators/common"
	cp "$RELEASE_SCRIPT" "${dir}/scripts/release.sh"
	chmod +x "${dir}/scripts/release.sh"

	printf 'v0.1.1\n' > "${dir}/VERSION"

	cat > "${dir}/go.mod" <<'EOF'
module github.com/example/pgtestdb

go 1.21.0
EOF

	cat > "${dir}/go.work" <<'EOF'
go 1.21.0

use (
	.
	./migrators/alpha
	./migrators/beta
)
EOF

	cat > "${dir}/README.md" <<'EOF'
# pgtestdb
![Latest Version](https://badgers.space/badge/latest%20version/v0.1.1/blueviolet?corner_radius=m)
Historical note: v0.1.1 fixed a bug.
EOF

	cat > "${dir}/CHANGELOG.md" <<'EOF'
# Changelog

## [v0.1.1] - 2024-10-15
Initial release.
EOF

	cat > "${dir}/migrators/alpha/go.mod" <<'EOF'
module github.com/example/pgtestdb/migrators/alpha

go 1.21.0

replace github.com/example/pgtestdb => ../../

require (
	github.com/example/pgtestdb v0.1.1 // direct dep
	github.com/example/pgtestdb/migrators/helper v0.1.1
)
EOF

	cat > "${dir}/migrators/beta/go.mod" <<'EOF'
module github.com/example/pgtestdb/migrators/beta

go 1.21.0

replace github.com/example/pgtestdb => ../..

require github.com/example/pgtestdb v0.1.1
EOF

	# migrators/common intentionally has no go.mod
	printf 'package common\n' > "${dir}/migrators/common/common.go"

	printf '%s\n' "$dir"
}

init_git_with_remote() {
	local dir="$1"
	local remote_dir="${dir}.bare.git"
	git init --bare -b main "$remote_dir" >/dev/null 2>&1 || git init --bare "$remote_dir" >/dev/null 2>&1
	git --git-dir="$remote_dir" config user.email "test@example.com"
	git --git-dir="$remote_dir" config user.name "Test User"
	git -C "$dir" init -b main >/dev/null 2>&1 || {
		git -C "$dir" init >/dev/null 2>&1
		git -C "$dir" checkout -b main >/dev/null 2>&1
	}
	git -C "$dir" config user.email "test@example.com"
	git -C "$dir" config user.name "Test User"
	git -C "$dir" add -A
	git -C "$dir" commit -m "initial commit" >/dev/null
	git -C "$dir" remote add origin "$remote_dir"
	git -C "$dir" push -u origin main >/dev/null 2>&1
	printf '%s\n' "$remote_dir"
}

make_stub_go() {
	local bin_dir="$1"
	local log_file="$2"
	local mode="${3:-ok}"
	mkdir -p "$bin_dir"
	cat > "${bin_dir}/go" <<EOF
#!/usr/bin/env bash
printf 'PWD=%s GOPROXY=%s GOWORK=%s ARGS=%s\n' "\$(pwd)" "\${GOPROXY:-}" "\${GOWORK:-}" "\$*" >> "${log_file}"
if [ "${mode}" = "fail-once" ]; then
	state="${bin_dir}/failed_once"
	if [ ! -f "\$state" ]; then
		: > "\$state"
		exit 1
	fi
elif [ "${mode}" = "always-fail" ]; then
	exit 1
fi
exit 0
EOF
	chmod +x "${bin_dir}/go"
}

make_stub_curl() {
	local bin_dir="$1"
	local log_file="$2"
	local mode="${3:-ok}"
	mkdir -p "$bin_dir"
	cat > "${bin_dir}/curl" <<EOF
#!/usr/bin/env bash
printf 'ARGS=%s\n' "\$*" >> "${log_file}"
if [ "${mode}" = "fail-once" ]; then
	state="${bin_dir}/failed_once"
	if [ ! -f "\$state" ]; then
		: > "\$state"
		exit 1
	fi
elif [ "${mode}" = "always-fail" ]; then
	exit 1
fi
exit 0
EOF
	chmod +x "${bin_dir}/curl"
}

# 1. Portability checks
if grep -En 'sed[[:space:]]+-i|mapfile|readarray|declare[[:space:]]+-A|\|&|&>' "$RELEASE_SCRIPT" >/dev/null; then
	fail "portability: scripts/release.sh contains non-Bash-3.2 or sed -i construct"
else
	pass "portability: no Bash 4+ or sed -i constructs"
fi

# 2. Help / usage / unknown command
help_out="$("$RELEASE_SCRIPT" help)"
assert_contains "help outputs usage" "$help_out" "Usage: scripts/release.sh"
assert_fails "no args exits non-zero" "Usage:" "$RELEASE_SCRIPT"
assert_fails "unknown command exits non-zero" "unknown command" "$RELEASE_SCRIPT" bogus

# 3. Real repository: modules, tags, check
real_modules="$("$RELEASE_SCRIPT" modules)"
expected_real_modules=".
migrators/atlasmigrator
migrators/bunmigrator
migrators/dbmatemigrator
migrators/golangmigrator
migrators/goosemigrator
migrators/pgmigrator
migrators/sqlmigrator
migrators/ternmigrator"
assert_eq "real modules lists root . first + all 8 migrators" "$expected_real_modules" "$real_modules"
assert_not_contains "real modules excludes migrators/common" "$real_modules" "migrators/common"
assert_fails "modules rejects extra arg" "no arguments" "$RELEASE_SCRIPT" modules extra

real_version="$(cat "${REPO_ROOT}/VERSION")"
real_tags="$("$RELEASE_SCRIPT" tags)"
expected_real_tags="${real_version}
migrators/atlasmigrator/${real_version}
migrators/bunmigrator/${real_version}
migrators/dbmatemigrator/${real_version}
migrators/golangmigrator/${real_version}
migrators/goosemigrator/${real_version}
migrators/pgmigrator/${real_version}
migrators/sqlmigrator/${real_version}
migrators/ternmigrator/${real_version}"
assert_eq "real tags matches VERSION" "$expected_real_tags" "$real_tags"

pre_tags="$("$RELEASE_SCRIPT" tags v1.2.3-rc.1)"
assert_contains "tags accepts prerelease semver" "$pre_tags" "migrators/ternmigrator/v1.2.3-rc.1"
assert_fails "tags rejects missing v prefix" "invalid version" "$RELEASE_SCRIPT" tags 1.2.3
assert_fails "tags rejects incomplete semver" "invalid version" "$RELEASE_SCRIPT" tags v1.2
assert_fails "tags rejects leading zero" "invalid version" "$RELEASE_SCRIPT" tags v01.2.3
assert_fails "tags rejects +build metadata" "invalid version" "$RELEASE_SCRIPT" tags v1.2.3+build.1
assert_fails "tags rejects extra args" "at most one" "$RELEASE_SCRIPT" tags v1.2.3 v1.2.4

real_check="$("$RELEASE_SCRIPT" check)"
assert_contains "real repo check passes" "$real_check" "OK: ${real_version}"
assert_fails "check rejects extra arg" "no arguments" "$RELEASE_SCRIPT" check extra

# 4. check error paths on fixtures
fx="$(create_fixture check-clean)"
assert_contains "fixture check passes" "$("${fx}/scripts/release.sh" check)" "OK: v0.1.1"

fx="$(create_fixture check-bad-version)"
printf '0.1.1\n' > "${fx}/VERSION"
assert_fails "check catches invalid VERSION" "not valid semver" "${fx}/scripts/release.sh" check

fx="$(create_fixture check-multiline-version)"
printf 'v0.1.1\nextra\n' > "${fx}/VERSION"
assert_fails "check catches multi-line VERSION" "exactly one line" "${fx}/scripts/release.sh" check

fx="$(create_fixture check-empty-version)"
: > "${fx}/VERSION"
assert_fails "check catches empty VERSION" "exactly one line" "${fx}/scripts/release.sh" check

fx="$(create_fixture check-req-drift)"
awk '{ sub(/v0\.1\.1/, "v0.1.0"); print }' "${fx}/migrators/alpha/go.mod" > "${fx}/migrators/alpha/go.mod.new"
mv "${fx}/migrators/alpha/go.mod.new" "${fx}/migrators/alpha/go.mod"
assert_fails "check catches migrator require drift" "requires github.com/example/pgtestdb v0.1.0, expected v0.1.1" "${fx}/scripts/release.sh" check

fx="$(create_fixture check-indirect-req)"
awk '{ if ($0 ~ /github\.com\/example\/pgtestdb v0\.1\.1/) print "	github.com/example/pgtestdb v0.1.1 // indirect"; else print }' "${fx}/migrators/alpha/go.mod" > "${fx}/migrators/alpha/go.mod.new"
mv "${fx}/migrators/alpha/go.mod.new" "${fx}/migrators/alpha/go.mod"
assert_fails "check catches indirect require" "must not be marked indirect" "${fx}/scripts/release.sh" check

fx="$(create_fixture check-missing-replace)"
awk '!/^replace /' "${fx}/migrators/beta/go.mod" > "${fx}/migrators/beta/go.mod.new"
mv "${fx}/migrators/beta/go.mod.new" "${fx}/migrators/beta/go.mod"
assert_fails "check catches missing replace" "missing 'replace" "${fx}/scripts/release.sh" check

fx="$(create_fixture check-bad-mod)"
awk '{ sub(/migrators\/alpha/, "migrators/wrong"); print }' "${fx}/migrators/alpha/go.mod" > "${fx}/migrators/alpha/go.mod.new"
mv "${fx}/migrators/alpha/go.mod.new" "${fx}/migrators/alpha/go.mod"
assert_fails "check catches mismatched module path" "expected 'github.com/example/pgtestdb/migrators/alpha'" "${fx}/scripts/release.sh" check

fx="$(create_fixture check-go-version-mismatch)"
awk '{ sub(/^go 1\.21\.0$/, "go 1.22.0"); print }' "${fx}/migrators/beta/go.mod" > "${fx}/migrators/beta/go.mod.new"
mv "${fx}/migrators/beta/go.mod.new" "${fx}/migrators/beta/go.mod"
assert_fails "check catches migrator go directive mismatch" "go directive is '1.22.0', expected '1.21.0'" "${fx}/scripts/release.sh" check

fx="$(create_fixture check-gowork-missing)"
awk '!/migrators\/beta/' "${fx}/go.work" > "${fx}/go.work.new"
mv "${fx}/go.work.new" "${fx}/go.work"
assert_fails "check catches missing migrator in go.work" "missing discovered migrator './migrators/beta'" "${fx}/scripts/release.sh" check

fx="$(create_fixture check-gowork-stale)"
awk '{ if ($0 == ")") print "	./migrators/common"; print }' "${fx}/go.work" > "${fx}/go.work.new"
mv "${fx}/go.work.new" "${fx}/go.work"
assert_fails "check catches stale go.work entry" "migrators/common/go.mod does not exist" "${fx}/scripts/release.sh" check

fx="$(create_fixture check-bad-badge)"
awk '{ sub(/\/v0\.1\.1\//, "/v0.0.9/"); print }' "${fx}/README.md" > "${fx}/README.md.new"
mv "${fx}/README.md.new" "${fx}/README.md"
assert_fails "check catches README badge mismatch" "latest version badge is 'v0.0.9', expected 'v0.1.1'" "${fx}/scripts/release.sh" check

fx="$(create_fixture check-no-migrators)"
rm -rf "${fx}/migrators/alpha" "${fx}/migrators/beta"
assert_fails "check catches zero migrators" "no migrator modules found" "${fx}/scripts/release.sh" check

fx="$(create_fixture check-no-gowork)"
rm -f "${fx}/go.work"
assert_fails "check catches missing go.work" "go.work not found" "${fx}/scripts/release.sh" check

fx="$(create_fixture check-no-readme)"
rm -f "${fx}/README.md"
assert_fails "check catches missing README.md" "README.md not found" "${fx}/scripts/release.sh" check

fx="$(create_fixture check-no-changelog)"
rm -f "${fx}/CHANGELOG.md"
assert_fails "check catches missing CHANGELOG.md" "CHANGELOG.md not found" "${fx}/scripts/release.sh" check

# 5. tidy
fx="$(create_fixture tidy-test)"
printf 'sum data\n' > "${fx}/go.work.sum"
tidy_log="${TMP_BASE}/tidy.log"
make_stub_go "${TMP_BASE}/bin-tidy" "$tidy_log" ok
PATH="${TMP_BASE}/bin-tidy:${PATH}" "${fx}/scripts/release.sh" tidy >/dev/null
tidy_calls="$(cat "$tidy_log")"
assert_contains "tidy runs root go mod tidy" "$tidy_calls" "PWD=${fx} GOPROXY= GOWORK= ARGS=mod tidy -go=1.21.0 -compat=1.21.0"
assert_contains "tidy runs alpha go mod tidy" "$tidy_calls" "PWD=${fx}/migrators/alpha GOPROXY= GOWORK= ARGS=mod tidy -go=1.21.0 -compat=1.21.0"
assert_contains "tidy runs beta go mod tidy" "$tidy_calls" "PWD=${fx}/migrators/beta GOPROXY= GOWORK= ARGS=mod tidy -go=1.21.0 -compat=1.21.0"
assert_not_contains "tidy skips migrators/common" "$tidy_calls" "migrators/common"
assert_contains "tidy runs go work sync" "$tidy_calls" "ARGS=work sync"
tidy_after_sync="$(awk 'seen { print } /ARGS=work sync/ { seen = 1 }' "$tidy_log")"
assert_contains "tidy re-tidies root after go work sync" "$tidy_after_sync" "PWD=${fx} GOPROXY= GOWORK= ARGS=mod tidy -go=1.21.0 -compat=1.21.0"
assert_contains "tidy re-tidies alpha after go work sync" "$tidy_after_sync" "PWD=${fx}/migrators/alpha GOPROXY= GOWORK= ARGS=mod tidy -go=1.21.0 -compat=1.21.0"
assert_contains "tidy re-tidies beta after go work sync" "$tidy_after_sync" "PWD=${fx}/migrators/beta GOPROXY= GOWORK= ARGS=mod tidy -go=1.21.0 -compat=1.21.0"
if [ ! -e "${fx}/go.work.sum" ]; then
	pass "tidy removes go.work.sum"
else
	fail "tidy removes go.work.sum" "file still exists"
fi

# 6. prepare
fx="$(create_fixture prepare-test)"
init_git_with_remote "$fx" >/dev/null
assert_fails "prepare requires version arg" "usage:" "${fx}/scripts/release.sh" prepare
assert_fails "prepare rejects invalid semver" "invalid version" "${fx}/scripts/release.sh" prepare 0.1.2
assert_fails "prepare rejects same version" "same as current VERSION" "${fx}/scripts/release.sh" prepare --no-tidy v0.1.1

printf 'dirty\n' >> "${fx}/README.md"
assert_fails "prepare rejects dirty tree" "not clean" "${fx}/scripts/release.sh" prepare --no-tidy v0.1.2
git -C "$fx" checkout -- README.md

git -C "$fx" tag v0.1.2
assert_fails "prepare rejects existing root tag" "already exists locally" "${fx}/scripts/release.sh" prepare --no-tidy v0.1.2
assert_eq "prepare did not mutate VERSION on failure" "v0.1.1" "$(cat "${fx}/VERSION")"
git -C "$fx" tag -d v0.1.2 >/dev/null

git -C "$fx" tag migrators/alpha/v0.1.2
assert_fails "prepare rejects existing migrator tag" "already exists locally" "${fx}/scripts/release.sh" prepare --no-tidy v0.1.2
git -C "$fx" tag -d migrators/alpha/v0.1.2 >/dev/null

chmod 0644 "${fx}/CHANGELOG.md"
"${fx}/scripts/release.sh" prepare --no-tidy v0.1.2 >/dev/null
assert_eq "prepare updates VERSION" "v0.1.2" "$(cat "${fx}/VERSION")"
readme_after="$(cat "${fx}/README.md")"
assert_contains "prepare updates README badge" "$readme_after" "latest%20version/v0.1.2/"
assert_contains "prepare preserves unrelated README version mention" "$readme_after" "Historical note: v0.1.1 fixed a bug."
alpha_after="$(cat "${fx}/migrators/alpha/go.mod")"
assert_contains "prepare updates block require with comment" "$alpha_after" "github.com/example/pgtestdb v0.1.2 // direct dep"
assert_contains "prepare does not touch prefixed module path" "$alpha_after" "github.com/example/pgtestdb/migrators/helper v0.1.1"
beta_after="$(cat "${fx}/migrators/beta/go.mod")"
assert_contains "prepare updates single-line require" "$beta_after" "require github.com/example/pgtestdb v0.1.2"
changelog_after="$(cat "${fx}/CHANGELOG.md")"
assert_contains "prepare inserts CHANGELOG stub" "$changelog_after" "## [v0.1.2]"
assert_contains "prepare inserts CHANGELOG TODO marker" "$changelog_after" "<!-- TODO:"
changelog_perm="$(ls -l "${fx}/CHANGELOG.md" | awk '{ print substr($1, 1, 10) }')"
assert_eq "prepare preserves CHANGELOG.md permissions (0644)" "-rw-r--r--" "$changelog_perm"
assert_contains "prepare leaves fixture check passing" "$("${fx}/scripts/release.sh" check)" "OK: v0.1.2"
assert_fails "check --publish rejects unfilled CHANGELOG TODO" "unfilled '<!-- TODO:'" "${fx}/scripts/release.sh" check --publish

fx_bad_prep="$(create_fixture prepare-missing-req)"
awk '!/require github\.com\/example\/pgtestdb/' "${fx_bad_prep}/migrators/beta/go.mod" > "${fx_bad_prep}/migrators/beta/go.mod.new"
mv "${fx_bad_prep}/migrators/beta/go.mod.new" "${fx_bad_prep}/migrators/beta/go.mod"
assert_fails "prepare aborts cleanly if require missing" "missing require" "${fx_bad_prep}/scripts/release.sh" prepare --no-tidy v0.1.2
assert_eq "prepare did not partially edit VERSION" "v0.1.1" "$(cat "${fx_bad_prep}/VERSION")"
# 7. goproxy ordering and retry
fx="$(create_fixture goproxy-test)"
gp_dry_out="$("${fx}/scripts/release.sh" goproxy --dry-run v0.1.1)"
assert_contains "goproxy --dry-run prints root .info URL with --max-time" "$gp_dry_out" "DRY RUN: curl -fsSL --max-time 30 https://proxy.golang.org/github.com/example/pgtestdb/@v/v0.1.1.info"
assert_contains "goproxy --dry-run prints root .mod URL with --max-time" "$gp_dry_out" "DRY RUN: curl -fsSL --max-time 30 https://proxy.golang.org/github.com/example/pgtestdb/@v/v0.1.1.mod"
assert_contains "goproxy --dry-run prints root .zip URL with --max-time" "$gp_dry_out" "DRY RUN: curl -fsSL --max-time 30 https://proxy.golang.org/github.com/example/pgtestdb/@v/v0.1.1.zip"
assert_contains "goproxy --dry-run prints migrator .info URL" "$gp_dry_out" "https://proxy.golang.org/github.com/example/pgtestdb/migrators/alpha/@v/v0.1.1.info"
assert_contains "goproxy --dry-run prints migrator .mod URL" "$gp_dry_out" "https://proxy.golang.org/github.com/example/pgtestdb/migrators/alpha/@v/v0.1.1.mod"
assert_contains "goproxy --dry-run prints migrator .zip URL" "$gp_dry_out" "https://proxy.golang.org/github.com/example/pgtestdb/migrators/alpha/@v/v0.1.1.zip"

gp_log="${TMP_BASE}/goproxy.log"
make_stub_curl "${TMP_BASE}/bin-gp" "$gp_log" ok
PATH="${TMP_BASE}/bin-gp:${PATH}" "${fx}/scripts/release.sh" goproxy --retries 2 --delay 0 v0.1.1 >/dev/null
gp_order="$(awk '{ print $NF }' "$gp_log")"
expected_gp_order="https://proxy.golang.org/github.com/example/pgtestdb/@v/v0.1.1.info
https://proxy.golang.org/github.com/example/pgtestdb/@v/v0.1.1.mod
https://proxy.golang.org/github.com/example/pgtestdb/@v/v0.1.1.zip
https://proxy.golang.org/github.com/example/pgtestdb/migrators/alpha/@v/v0.1.1.info
https://proxy.golang.org/github.com/example/pgtestdb/migrators/alpha/@v/v0.1.1.mod
https://proxy.golang.org/github.com/example/pgtestdb/migrators/alpha/@v/v0.1.1.zip
https://proxy.golang.org/github.com/example/pgtestdb/migrators/beta/@v/v0.1.1.info
https://proxy.golang.org/github.com/example/pgtestdb/migrators/beta/@v/v0.1.1.mod
https://proxy.golang.org/github.com/example/pgtestdb/migrators/beta/@v/v0.1.1.zip"
assert_eq "goproxy warms root first then migrators (.info, .mod, .zip)" "$expected_gp_order" "$gp_order"
assert_contains "goproxy passes --max-time to curl" "$(cat "$gp_log")" "--max-time 30"

gp_env_log="${TMP_BASE}/goproxy-env.log"
make_stub_curl "${TMP_BASE}/bin-gp-env" "$gp_env_log" ok
GOPROXY_BASE_URL="https://example.proxy/" GOPROXY_RETRIES=2 GOPROXY_RETRY_DELAY=0 GOPROXY_TIMEOUT=15 PATH="${TMP_BASE}/bin-gp-env:${PATH}" "${fx}/scripts/release.sh" goproxy v0.1.1 >/dev/null
assert_contains "goproxy respects GOPROXY_BASE_URL" "$(cat "$gp_env_log")" "https://example.proxy/github.com/example/pgtestdb/@v/v0.1.1.info"
assert_contains "goproxy respects GOPROXY_TIMEOUT" "$(cat "$gp_env_log")" "--max-time 15"

gp_retry_log="${TMP_BASE}/goproxy-retry.log"
make_stub_curl "${TMP_BASE}/bin-gp-retry" "$gp_retry_log" fail-once
PATH="${TMP_BASE}/bin-gp-retry:${PATH}" "${fx}/scripts/release.sh" goproxy --retries 2 --delay 0 v0.1.1 >/dev/null
retry_lines="$(awk 'END { print NR }' "$gp_retry_log")"
assert_eq "goproxy retries after transient failure" "10" "$retry_lines"

gp_fail_log="${TMP_BASE}/goproxy-fail.log"
make_stub_curl "${TMP_BASE}/bin-gp-fail" "$gp_fail_log" always-fail
assert_fails "goproxy fails after exhausting retries" "after 2 attempt" env PATH="${TMP_BASE}/bin-gp-fail:${PATH}" "${fx}/scripts/release.sh" goproxy --retries 2 --delay 0 v0.1.1
assert_fails "goproxy rejects invalid retries" "positive integer" "${fx}/scripts/release.sh" goproxy --retries 0
assert_fails "goproxy rejects invalid timeout" "positive integer" "${fx}/scripts/release.sh" goproxy --timeout 0
# 8. publish error paths & end-to-end bare-remote push
fx="$(create_fixture publish-guards)"
remote_dir="$(init_git_with_remote "$fx")"

# Dirty working tree
printf 'dirty\n' >> "${fx}/README.md"
assert_fails "publish rejects dirty working tree" "not clean" "${fx}/scripts/release.sh" publish --dry-run
git -C "$fx" checkout -- README.md

# Wrong branch
git -C "$fx" checkout -b feature >/dev/null 2>&1
assert_fails "publish rejects non-main branch" "must publish from branch 'main'" "${fx}/scripts/release.sh" publish --dry-run
git -C "$fx" checkout main >/dev/null 2>&1

# Detached HEAD
git -C "$fx" checkout --detach HEAD >/dev/null 2>&1
assert_fails "publish rejects detached HEAD" "detached" "${fx}/scripts/release.sh" publish --dry-run
git -C "$fx" checkout main >/dev/null 2>&1

# Version mismatch
assert_fails "publish rejects mismatched version arg" "does not match VERSION" "${fx}/scripts/release.sh" publish --dry-run v9.9.9

# Missing remote
assert_fails "publish rejects missing remote" "does not exist" "${fx}/scripts/release.sh" publish --remote nope --dry-run

# Missing CHANGELOG section
printf '# Changelog\n' > "${fx}/CHANGELOG.md"
git -C "$fx" add CHANGELOG.md
git -C "$fx" commit -m "remove changelog entry" >/dev/null
git -C "$fx" push origin main >/dev/null 2>&1
assert_fails "publish rejects missing CHANGELOG entry" "CHANGELOG.md does not contain" "${fx}/scripts/release.sh" publish --dry-run
git -C "$fx" revert --no-edit HEAD >/dev/null
git -C "$fx" push origin main >/dev/null 2>&1

# Diverged local HEAD vs remote
printf 'unpushed\n' >> "${fx}/migrators/common/common.go"
git -C "$fx" add migrators/common/common.go
git -C "$fx" commit -m "unpushed commit" >/dev/null
assert_fails "publish rejects diverged HEAD" "does not match origin/main" "${fx}/scripts/release.sh" publish --dry-run
git -C "$fx" push origin main >/dev/null 2>&1

# Dry run creates no tags
dry_out="$("${fx}/scripts/release.sh" publish --dry-run)"
assert_contains "publish dry-run reports tags" "$dry_out" "DRY RUN: would create annotated tags"
assert_eq "publish dry-run creates no local tags" "" "$(git -C "$fx" tag -l)"
assert_eq "publish dry-run creates no remote tags" "" "$(git --git-dir="$remote_dir" tag -l)"

# Existing local tag blocks publish
git -C "$fx" tag -a v0.1.1 -m "preexisting"
assert_fails "publish rejects existing local tag" "already exists locally" "${fx}/scripts/release.sh" publish --skip-goproxy
git -C "$fx" tag -d v0.1.1 >/dev/null

# Existing remote tag blocks publish without creating local tags
git -C "$fx" tag -a migrators/beta/v0.1.1 -m "remote preexisting"
git -C "$fx" push origin refs/tags/migrators/beta/v0.1.1 >/dev/null 2>&1
git -C "$fx" tag -d migrators/beta/v0.1.1 >/dev/null
assert_fails "publish rejects existing remote tag" "already exists on remote" "${fx}/scripts/release.sh" publish --skip-goproxy
assert_eq "publish creates no local tags when remote tag exists" "" "$(git -C "$fx" tag -l)"
git --git-dir="$remote_dir" tag -d migrators/beta/v0.1.1 >/dev/null

# Regression: semver rejects multiline and leading-zero numeric prerelease
assert_fails "tags rejects multiline version" "invalid version" "${fx}/scripts/release.sh" tags $'v1.2.3\ninvalid'
assert_fails "tags rejects numeric prerelease with leading zero" "invalid version" "${fx}/scripts/release.sh" tags v1.2.3-01

# Regression: changelog check requires a real heading at column 1 (not inline text)
fx_inline="$(create_fixture inline-changelog)"
printf '# Changelog\n\nSee ## [v0.1.1] for notes.\n' > "${fx_inline}/CHANGELOG.md"
assert_fails "check rejects inline non-heading changelog mention" "CHANGELOG.md does not contain" "${fx_inline}/scripts/release.sh" check

# Regression: publish --dry-run does not import unrelated remote tags
git --git-dir="$remote_dir" tag -a unrelated-remote-tag -m "unrelated" HEAD
unrelated_dry_out="$("${fx}/scripts/release.sh" publish --dry-run)"
assert_contains "publish dry-run succeeds with unrelated remote tag" "$unrelated_dry_out" "DRY RUN: would create annotated tags"
assert_eq "publish dry-run does not import unrelated remote tags" "" "$(git -C "$fx" tag -l)"
git --git-dir="$remote_dir" tag -d unrelated-remote-tag >/dev/null

# Regression: check --publish and prepare guard ls-remote --tags failures
real_git="$(command -v git)"
fail_tags_bin="${TMP_BASE}/bin-git-fail-tags"
mkdir -p "$fail_tags_bin"
cat > "${fail_tags_bin}/git" <<EOF
#!/usr/bin/env bash
case " \$* " in
	*" ls-remote --tags "*) exit 128 ;;
esac
exec "${real_git}" "\$@"
EOF
chmod +x "${fail_tags_bin}/git"
if ls_remote_out="$(PATH="${fail_tags_bin}:${PATH}" "${fx}/scripts/release.sh" check --publish 2>&1)"; then
	fail "check --publish fails when ls-remote --tags fails" "expected non-zero exit"
else
	assert_contains "check --publish records ls-remote --tags failure via check_fail" "$ls_remote_out" "FAIL: failed to query remote 'origin' for tags"
	assert_contains "check --publish completes consistency check summary on ls-remote --tags failure" "$ls_remote_out" "1 consistency check(s) failed"
fi
assert_fails "prepare reports ls-remote --tags failure cleanly" "failed to query remote 'origin' for tags" env PATH="${fail_tags_bin}:${PATH}" "${fx}/scripts/release.sh" prepare --no-tidy v0.1.2
assert_eq "prepare did not mutate VERSION on ls-remote --tags failure" "v0.1.1" "$(cat "${fx}/VERSION")"

# Regression: publish validates GOPROXY env vars and curl availability BEFORE creating any tags
assert_fails "publish rejects invalid GOPROXY_RETRIES before tagging" "positive integer" env GOPROXY_RETRIES=0 "${fx}/scripts/release.sh" publish
assert_eq "publish with invalid GOPROXY_RETRIES creates no local tags" "" "$(git -C "$fx" tag -l)"
assert_eq "publish with invalid GOPROXY_RETRIES creates no remote tags" "" "$(git --git-dir="$remote_dir" tag -l)"

assert_fails "publish rejects invalid GOPROXY_RETRY_DELAY before tagging" "non-negative integer" env GOPROXY_RETRY_DELAY=nope "${fx}/scripts/release.sh" publish
assert_eq "publish with invalid GOPROXY_RETRY_DELAY creates no local tags" "" "$(git -C "$fx" tag -l)"
assert_eq "publish with invalid GOPROXY_RETRY_DELAY creates no remote tags" "" "$(git --git-dir="$remote_dir" tag -l)"

assert_fails "publish rejects invalid GOPROXY_TIMEOUT before tagging" "positive integer" env GOPROXY_TIMEOUT=0 "${fx}/scripts/release.sh" publish
assert_eq "publish with invalid GOPROXY_TIMEOUT creates no local tags" "" "$(git -C "$fx" tag -l)"

no_curl_bin="${TMP_BASE}/bin-nocurl"
mkdir -p "$no_curl_bin"
for tool in bash git awk grep sort dirname cat rm mktemp date sleep; do
	tool_path="$(command -v "$tool" || true)"
	if [ -n "$tool_path" ]; then
		ln -s "$tool_path" "${no_curl_bin}/${tool}"
	fi
done
assert_fails "publish rejects missing curl before tagging" "curl command not found" env PATH="$no_curl_bin" "${fx}/scripts/release.sh" publish
assert_eq "publish with missing curl creates no local tags" "" "$(git -C "$fx" tag -l)"
assert_eq "publish with missing curl creates no remote tags" "" "$(git --git-dir="$remote_dir" tag -l)"
dry_nocurl_out="$(PATH="$no_curl_bin" "${fx}/scripts/release.sh" publish --dry-run)"
assert_contains "publish --dry-run does not require curl" "$dry_nocurl_out" "DRY RUN: would create annotated tags"

# End-to-end publish to bare remote with stubbed curl
pub_log="${TMP_BASE}/publish-curl.log"
make_stub_curl "${TMP_BASE}/bin-pub" "$pub_log" ok
PATH="${TMP_BASE}/bin-pub:${PATH}" "${fx}/scripts/release.sh" publish >/dev/null

head_sha="$(git -C "$fx" rev-parse HEAD)"
for tag in v0.1.1 migrators/alpha/v0.1.1 migrators/beta/v0.1.1; do
	assert_eq "remote tag ${tag} is annotated" "tag" "$(git --git-dir="$remote_dir" cat-file -t "refs/tags/${tag}")"
	assert_eq "remote tag ${tag} points to HEAD" "$head_sha" "$(git --git-dir="$remote_dir" rev-parse "refs/tags/${tag}^{commit}")"
done

pub_gp_order="$(awk '{ print $NF }' "$pub_log")"
expected_pub_gp_order="https://proxy.golang.org/github.com/example/pgtestdb/@v/v0.1.1.info
https://proxy.golang.org/github.com/example/pgtestdb/@v/v0.1.1.mod
https://proxy.golang.org/github.com/example/pgtestdb/@v/v0.1.1.zip
https://proxy.golang.org/github.com/example/pgtestdb/migrators/alpha/@v/v0.1.1.info
https://proxy.golang.org/github.com/example/pgtestdb/migrators/alpha/@v/v0.1.1.mod
https://proxy.golang.org/github.com/example/pgtestdb/migrators/alpha/@v/v0.1.1.zip
https://proxy.golang.org/github.com/example/pgtestdb/migrators/beta/@v/v0.1.1.info
https://proxy.golang.org/github.com/example/pgtestdb/migrators/beta/@v/v0.1.1.mod
https://proxy.golang.org/github.com/example/pgtestdb/migrators/beta/@v/v0.1.1.zip"
assert_eq "publish warms proxy.golang.org root first then migrators" "$expected_pub_gp_order" "$pub_gp_order"
assert_contains "publish passes --max-time to curl" "$(cat "$pub_log")" "--max-time 30"

# Publish with --skip-goproxy
fx_skip="$(create_fixture publish-skip)"
remote_skip="$(init_git_with_remote "$fx_skip")"
skip_log="${TMP_BASE}/publish-skip-curl.log"
make_stub_curl "${TMP_BASE}/bin-skip" "$skip_log" ok
PATH="${TMP_BASE}/bin-skip:${PATH}" "${fx_skip}/scripts/release.sh" publish --skip-goproxy >/dev/null
assert_eq "publish --skip-goproxy pushes all tags" "3" "$(git --git-dir="$remote_skip" tag -l | awk 'END { print NR }')"
if [ ! -e "$skip_log" ]; then
	pass "publish --skip-goproxy does not invoke curl"
else
	fail "publish --skip-goproxy does not invoke curl" "curl was called: $(cat "$skip_log")"
fi

printf '\nResults: %d passed, %d failed\n' "$PASS_COUNT" "$FAIL_COUNT"
if [ "$FAIL_COUNT" -ne 0 ]; then
	exit 1
fi
