#!/usr/bin/env bash
# Portable (Bash 3.2+) release helper for the multi-module pgtestdb repository.

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"

die() {
	printf 'error: %s\n' "$*" >&2
	exit 1
}

info() {
	printf '%s\n' "$*"
}

warn() {
	printf 'warning: %s\n' "$*" >&2
}

usage() {
	cat <<'EOF'
Usage: scripts/release.sh <command> [options] [args]

Commands:
  modules                     List root (.) and discovered migrator directories
  tags [version]              List release git tags (defaults to VERSION)
  check [options]             Validate VERSION, go.mod files, go.work, README badge, CHANGELOG
  tidy                        Run go mod tidy across root and discovered migrators + go work sync
  prepare [options] <version> Update VERSION, README badge, migrator go.mod, and CHANGELOG stub
  publish [options] [version] Create annotated tags, atomically push, and warm proxy.golang.org
  goproxy [options] [version] Warm proxy.golang.org (root module first, then migrators)
  help                        Show this help message

Check options:
  --publish                   Run full publish preflight checks (TODOs, git state, remote, tags)
  --remote <name>             Git remote to check (default: origin)
  --branch <name>             Required branch name (default: main)

Prepare options:
  --no-tidy                   Skip running tidy after updating module versions
  --allow-dirty               Allow running with uncommitted changes

Publish options:
  --remote <name>             Git remote to push to (default: origin)
  --branch <name>             Required branch to publish from (default: main)
  --skip-goproxy              Skip proxy.golang.org warming after pushing tags
  --dry-run                   Verify checks and print actions without tagging or pushing

Goproxy options:
  --dry-run                   Print URLs that would be warmed without calling curl
  --retries <n>               Number of attempts per module (default: $GOPROXY_RETRIES or 5)
  --delay <seconds>           Seconds to wait between retries (default: $GOPROXY_RETRY_DELAY or 2)
  --timeout <seconds>         Per-request curl timeout in seconds (default: $GOPROXY_TIMEOUT or 30)
EOF
}

is_valid_semver() {
	local ver="$1"
	case "$ver" in
		*$'\n'*|*$'\r'*) return 1 ;;
	esac
	printf '%s\n' "$ver" | grep -Eq '^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-(0|[1-9][0-9]*|[0-9]*[A-Za-z-][0-9A-Za-z-]*)(\.(0|[1-9][0-9]*|[0-9]*[A-Za-z-][0-9A-Za-z-]*))*)?$'
}

is_nonneg_int() {
	printf '%s\n' "$1" | grep -Eq '^[0-9]+$'
}

is_pos_int() {
	printf '%s\n' "$1" | grep -Eq '^[1-9][0-9]*$'
}

# Read a single-line VERSION file without accepting trailing whitespace or extra lines.
read_version_file() {
	local version_file="${REPO_ROOT}/VERSION"
	if [ ! -f "$version_file" ]; then
		die "VERSION file not found at ${version_file}"
	fi
	local line_count
	line_count="$(awk 'END { print NR }' "$version_file")"
	if [ "$line_count" -ne 1 ]; then
		die "VERSION must contain exactly one line (found ${line_count})"
	fi
	local raw
	raw="$(awk 'NR == 1 { print }' "$version_file")"
	case "$raw" in
		*$'\r'*)
			die "VERSION contains CR line ending"
			;;
		"")
			die "VERSION is empty"
			;;
	esac
	if ! is_valid_semver "$raw"; then
		die "VERSION '${raw}' is not valid semver (expected vX.Y.Z[-pre])"
	fi
	printf '%s\n' "$raw"
}

# Read the `module <path>` directive from a go.mod file.
read_gomod_module() {
	local gomod="$1"
	if [ ! -f "$gomod" ]; then
		die "go.mod not found at ${gomod}"
	fi
	awk '
		{
			line = $0
			sub(/\r$/, "", line)
			sub(/\/\/.*$/, "", line)
			if (line ~ /^[[:space:]]*module[[:space:]]+/) {
				sub(/^[[:space:]]*module[[:space:]]+/, "", line)
				sub(/[[:space:]]+$/, "", line)
				gsub(/^"|"$/, "", line)
				print line
				found = 1
				exit
			}
		}
		END {
			if (!found) exit 1
		}
	' "$gomod"
}

# Read the `go <version>` directive from a go.mod or go.work file.
read_go_directive() {
	local file="$1"
	if [ ! -f "$file" ]; then
		return 1
	fi
	awk '
		{
			line = $0
			sub(/\r$/, "", line)
			sub(/\/\/.*$/, "", line)
			if (line ~ /^[[:space:]]*go[[:space:]]+/) {
				sub(/^[[:space:]]*go[[:space:]]+/, "", line)
				sub(/[[:space:]]+$/, "", line)
				print line
				found = 1
				exit
			}
		}
		END {
			if (!found) exit 1
		}
	' "$file"
}

# Extract the direct require version for target_mod from a go.mod file.
# Prints: "<version>" if direct, "<version> indirect" if marked indirect, or exits 1 if absent.
read_gomod_require() {
	local gomod="$1"
	local target_mod="$2"
	awk -v target="$target_mod" '
		BEGIN {
			in_req = 0
			found = 0
		}
		{
			raw = $0
			sub(/\r$/, "", raw)
			comment = ""
			cpos = index(raw, "//")
			if (cpos > 0) {
				comment = substr(raw, cpos + 2)
				line = substr(raw, 1, cpos - 1)
			} else {
				line = raw
			}
			# Trim leading/trailing whitespace
			sub(/^[[:space:]]+/, "", line)
			sub(/[[:space:]]+$/, "", line)
			if (line == "") next

			if (in_req) {
				if (line == ")") {
					in_req = 0
					next
				}
				n = split(line, f, /[[:space:]]+/)
				if (n >= 2 && f[1] == target) {
					found = 1
					if (comment ~ /(^|[[:space:]])indirect([[:space:]]|$)/) {
						print f[2] " indirect"
					} else {
						print f[2]
					}
					exit
				}
				next
			}

			if (line ~ /^require[[:space:]]*\($/) {
				in_req = 1
				next
			}
			if (line ~ /^require[[:space:]]+/) {
				rest = line
				sub(/^require[[:space:]]+/, "", rest)
				n = split(rest, f, /[[:space:]]+/)
				if (n >= 2 && f[1] == target) {
					found = 1
					if (comment ~ /(^|[[:space:]])indirect([[:space:]]|$)/) {
						print f[2] " indirect"
					} else {
						print f[2]
					}
					exit
				}
			}
		}
		END {
			if (!found) exit 1
		}
	' "$gomod"
}

# Check whether gomod contains `replace <target_mod> => ../..` (with optional trailing slash).
has_local_replace() {
	local gomod="$1"
	local target_mod="$2"
	awk -v target="$target_mod" '
		BEGIN {
			in_rep = 0
			found = 0
		}
		{
			line = $0
			sub(/\r$/, "", line)
			sub(/\/\/.*$/, "", line)
			sub(/^[[:space:]]+/, "", line)
			sub(/[[:space:]]+$/, "", line)
			if (line == "") next

			if (in_rep) {
				if (line == ")") {
					in_rep = 0
					next
				}
				n = split(line, f, /[[:space:]]+/)
				if (n == 3 && f[1] == target && f[2] == "=>" && (f[3] == "../.." || f[3] == "../../")) {
					found = 1
					exit
				}
				next
			}

			if (line ~ /^replace[[:space:]]*\($/) {
				in_rep = 1
				next
			}
			if (line ~ /^replace[[:space:]]+/) {
				rest = line
				sub(/^replace[[:space:]]+/, "", rest)
				n = split(rest, f, /[[:space:]]+/)
				if (n == 3 && f[1] == target && f[2] == "=>" && (f[3] == "../.." || f[3] == "../../")) {
					found = 1
					exit
				}
			}
		}
		END {
			if (!found) exit 1
		}
	' "$gomod"
}

# List normalized `use` entries from go.work (one per line).
read_gowork_uses() {
	local gowork="$1"
	awk '
		BEGIN { in_use = 0 }
		{
			line = $0
			sub(/\r$/, "", line)
			sub(/\/\/.*$/, "", line)
			sub(/^[[:space:]]+/, "", line)
			sub(/[[:space:]]+$/, "", line)
			if (line == "") next

			if (in_use) {
				if (line == ")") {
					in_use = 0
					next
				}
				entry = line
			} else if (line ~ /^use[[:space:]]*\($/) {
				in_use = 1
				next
			} else if (line ~ /^use[[:space:]]+/) {
				entry = line
				sub(/^use[[:space:]]+/, "", entry)
			} else {
				next
			}

			gsub(/^"|"$/, "", entry)
			sub(/^\.\//, "", entry)
			sub(/\/$/, "", entry)
			if (entry == "") entry = "."
			print entry
		}
	' "$gowork"
}

# Extract badge version from README.md badgers.space URL (if present).
read_readme_badge_version() {
	local readme="$1"
	awk '
		BEGIN {
			prefix = "https://badgers.space/badge/latest%20version/"
			plen = length(prefix)
			found = 0
		}
		{
			pos = index($0, prefix)
			if (pos > 0) {
				rest = substr($0, pos + plen)
				slash = index(rest, "/")
				if (slash > 1) {
					print substr(rest, 1, slash - 1)
					found = 1
					exit
				}
			}
		}
		END {
			if (!found) exit 1
		}
	' "$readme"
}

# Dynamically discover migrator directories via migrators/*/go.mod (excludes migrators/common).
MIGRATOR_DIRS=()
discover_migrators() {
	MIGRATOR_DIRS=()
	local matches=()
	local gomod
	for gomod in "${REPO_ROOT}"/migrators/*/go.mod; do
		[ -f "$gomod" ] || continue
		local rel="${gomod#"${REPO_ROOT}/"}"
		matches+=("${rel%/go.mod}")
	done
	if [ "${#matches[@]}" -eq 0 ]; then
		return 0
	fi
	local dir
	while IFS= read -r dir; do
		[ -n "$dir" ] && MIGRATOR_DIRS+=("$dir")
	done < <(printf '%s\n' "${matches[@]}" | LC_ALL=C sort)
}

resolve_version_arg() {
	if [ "$#" -eq 0 ]; then
		read_version_file
	elif [ "$#" -eq 1 ]; then
		local ver="$1"
		if ! is_valid_semver "$ver"; then
			die "invalid version '${ver}' (expected vX.Y.Z[-pre])"
		fi
		printf '%s\n' "$ver"
	else
		die "expected at most one version argument, got $#"
	fi
}

cmd_modules() {
	if [ "$#" -ne 0 ]; then
		die "modules takes no arguments"
	fi
	discover_migrators
	printf '.\n'
	local dir
	for dir in ${MIGRATOR_DIRS[@]+"${MIGRATOR_DIRS[@]}"}; do
		printf '%s\n' "$dir"
	done
}

cmd_tags() {
	local version
	version="$(resolve_version_arg "$@")"
	discover_migrators
	printf '%s\n' "$version"
	local dir
	for dir in ${MIGRATOR_DIRS[@]+"${MIGRATOR_DIRS[@]}"}; do
		printf '%s/%s\n' "$dir" "$version"
	done
}

changelog_has_heading() {
	local file="$1"
	local version="$2"
	awk -v ver="$version" '
		BEGIN {
			header = "## [" ver "]"
			hlen = length(header)
			found = 0
		}
		{
			line = $0
			sub(/\r$/, "", line)
			if (index(line, header) == 1 && (length(line) == hlen || substr(line, hlen + 1, 1) ~ /[[:space:]]/)) {
				found = 1
				exit 0
			}
		}
		END {
			exit(found ? 0 : 1)
		}
	' "$file"
}

changelog_section_has_todo() {
	local file="$1"
	local version="$2"
	awk -v ver="$version" '
		BEGIN {
			header = "## [" ver "]"
			hlen = length(header)
			in_sec = 0
			found_todo = 0
		}
		{
			line = $0
			sub(/\r$/, "", line)
			if (index(line, "## [") == 1) {
				if (in_sec) {
					in_sec = 0
				} else if (index(line, header) == 1 && (length(line) == hlen || substr(line, hlen + 1, 1) ~ /[[:space:]]/)) {
					in_sec = 1
				}
			}
			if (in_sec && index(line, "<!-- TODO:") > 0) {
				found_todo = 1
				exit 0
			}
		}
		END {
			exit(found_todo ? 0 : 1)
		}
	' "$file"
}

insert_changelog_stub() {
	local file="$1"
	local version="$2"
	local today="$3"
	local tmp
	tmp="$(mktemp "${file}.XXXXXX")"
	if ! awk -v ver="$version" -v today="$today" '
		BEGIN { inserted = 0 }
		!inserted && index($0, "## [") == 1 {
			print "## [" ver "] - " today
			print ""
			print "<!-- TODO: fill in release notes for " ver " -->"
			print ""
			inserted = 1
		}
		{ print }
		END {
			if (!inserted) {
				print ""
				print "## [" ver "] - " today
				print ""
				print "<!-- TODO: fill in release notes for " ver " -->"
			}
		}
	' "$file" > "$tmp"; then
		rm -f "$tmp"
		return 1
	fi
	cat "$tmp" > "$file"
	rm -f "$tmp"
}

cmd_check() {
	local publish_mode=0
	local remote="origin"
	local required_branch="main"

	while [ "$#" -gt 0 ]; do
		case "$1" in
			--publish)
				publish_mode=1
				shift
				;;
			--remote)
				[ "$#" -ge 2 ] || die "--remote requires a value"
				remote="$2"
				shift 2
				;;
			--branch)
				[ "$#" -ge 2 ] || die "--branch requires a value"
				required_branch="$2"
				shift 2
				;;
			--*)
				die "unknown option for check: $1"
				;;
			*)
				die "check takes no arguments"
				;;
		esac
	done

	local errors=0
	check_fail() {
		printf 'FAIL: %s\n' "$*" >&2
		errors=$((errors + 1))
	}

	local version=""
	if ! version="$(read_version_file 2>&1)"; then
		check_fail "$version"
		version=""
	fi

	local root_mod=""
	if [ ! -f "${REPO_ROOT}/go.mod" ]; then
		check_fail "root go.mod not found"
	elif ! root_mod="$(read_gomod_module "${REPO_ROOT}/go.mod")"; then
		check_fail "could not read module path from root go.mod"
		root_mod=""
	fi

	local root_go=""
	if [ -f "${REPO_ROOT}/go.mod" ]; then
		root_go="$(read_go_directive "${REPO_ROOT}/go.mod" || true)"
		if [ -z "$root_go" ]; then
			check_fail "could not read go directive from root go.mod"
		fi
	fi

	discover_migrators
	if [ "${#MIGRATOR_DIRS[@]}" -eq 0 ]; then
		check_fail "no migrator modules found matching migrators/*/go.mod"
	fi

	local dir gomod mod expected_mod req_info req_ver mig_go
	for dir in ${MIGRATOR_DIRS[@]+"${MIGRATOR_DIRS[@]}"}; do
		gomod="${REPO_ROOT}/${dir}/go.mod"
		if [ -n "$root_mod" ]; then
			expected_mod="${root_mod}/${dir}"
			if ! mod="$(read_gomod_module "$gomod")"; then
				check_fail "${dir}/go.mod: missing module directive"
			elif [ "$mod" != "$expected_mod" ]; then
				check_fail "${dir}/go.mod: module is '${mod}', expected '${expected_mod}'"
			fi

			if ! has_local_replace "$gomod" "$root_mod"; then
				check_fail "${dir}/go.mod: missing 'replace ${root_mod} => ../..' directive"
			fi

			if ! req_info="$(read_gomod_require "$gomod" "$root_mod")"; then
				check_fail "${dir}/go.mod: missing require for '${root_mod}'"
			else
				case "$req_info" in
					*" indirect")
						check_fail "${dir}/go.mod: require '${root_mod}' must not be marked indirect"
						;;
				esac
				req_ver="${req_info%% *}"
				if [ -n "$version" ] && [ "$req_ver" != "$version" ]; then
					check_fail "${dir}/go.mod: requires ${root_mod} ${req_ver}, expected ${version}"
				fi
			fi
		fi

		if [ -n "$root_go" ]; then
			mig_go="$(read_go_directive "$gomod" || true)"
			if [ -z "$mig_go" ]; then
				check_fail "${dir}/go.mod: missing go directive"
			elif [ "$mig_go" != "$root_go" ]; then
				check_fail "${dir}/go.mod: go directive is '${mig_go}', expected '${root_go}'"
			fi
		fi
	done

	local gowork="${REPO_ROOT}/go.work"
	if [ ! -f "$gowork" ]; then
		check_fail "go.work not found"
	else
		local work_go
		work_go="$(read_go_directive "$gowork" || true)"
		if [ -n "$root_go" ] && [ "$work_go" != "$root_go" ]; then
			check_fail "go.work: go directive is '${work_go}', expected '${root_go}'"
		fi

		local work_uses=()
		local entry
		while IFS= read -r entry; do
			[ -n "$entry" ] && work_uses+=("$entry")
		done < <(read_gowork_uses "$gowork")

		local has_root=0
		for entry in ${work_uses[@]+"${work_uses[@]}"}; do
			if [ "$entry" = "." ]; then
				has_root=1
				continue
			fi
			if [ ! -f "${REPO_ROOT}/${entry}/go.mod" ]; then
				check_fail "go.work: lists '${entry}' but ${entry}/go.mod does not exist"
			fi
		done
		if [ "$has_root" -ne 1 ]; then
			check_fail "go.work: missing '.' entry"
		fi

		for dir in ${MIGRATOR_DIRS[@]+"${MIGRATOR_DIRS[@]}"}; do
			local found_in_work=0
			for entry in ${work_uses[@]+"${work_uses[@]}"}; do
				if [ "$entry" = "$dir" ]; then
					found_in_work=1
					break
				fi
			done
			if [ "$found_in_work" -ne 1 ]; then
				check_fail "go.work: missing discovered migrator './${dir}'"
			fi
		done
	fi

	local readme="${REPO_ROOT}/README.md"
	if [ ! -f "$readme" ]; then
		check_fail "README.md not found"
	else
		local badge_ver
		if badge_ver="$(read_readme_badge_version "$readme")"; then
			if [ -n "$version" ] && [ "$badge_ver" != "$version" ]; then
				check_fail "README.md: latest version badge is '${badge_ver}', expected '${version}'"
			fi
		else
			check_fail "README.md: could not find latest version badge URL"
		fi
	fi

	local changelog="${REPO_ROOT}/CHANGELOG.md"
	if [ ! -f "$changelog" ]; then
		check_fail "CHANGELOG.md not found"
	elif [ -n "$version" ]; then
		if ! changelog_has_heading "$changelog" "$version"; then
			check_fail "CHANGELOG.md does not contain a '## [${version}]' section"
		elif [ "$publish_mode" -eq 1 ]; then
			if changelog_section_has_todo "$changelog" "$version"; then
				check_fail "CHANGELOG.md section for ${version} contains unfilled '<!-- TODO:' comment"
			fi
		fi
	fi

	if [ "$publish_mode" -eq 1 ]; then
		if ! git -C "$REPO_ROOT" rev-parse --git-dir >/dev/null 2>&1; then
			check_fail "not a git repository: ${REPO_ROOT}"
		else
			local dirty
			dirty="$(git -C "$REPO_ROOT" status --porcelain)"
			if [ -n "$dirty" ]; then
				check_fail "working tree is not clean; commit or stash changes before publishing"
			fi

			local current_branch
			current_branch="$(git -C "$REPO_ROOT" symbolic-ref --short -q HEAD || true)"
			if [ -z "$current_branch" ]; then
				check_fail "HEAD is detached; checkout branch '${required_branch}' before publishing"
			elif [ "$current_branch" != "$required_branch" ]; then
				check_fail "must publish from branch '${required_branch}' (current branch is '${current_branch}')"
			fi

			local has_remote=0
			if ! git -C "$REPO_ROOT" remote get-url "$remote" >/dev/null 2>&1; then
				check_fail "git remote '${remote}' does not exist"
			else
				has_remote=1
			fi

			local head_sha remote_head_sha
			head_sha="$(git -C "$REPO_ROOT" rev-parse HEAD)"
			if [ "$has_remote" -eq 1 ]; then
				if ! remote_head_sha="$(git -C "$REPO_ROOT" ls-remote --heads "$remote" "refs/heads/${required_branch}" 2>/dev/null | awk 'NR == 1 { print $1 }')"; then
					check_fail "failed to query remote '${remote}' for branch '${required_branch}'"
				elif [ -z "$remote_head_sha" ]; then
					check_fail "remote branch '${remote}/${required_branch}' does not exist"
				elif [ "$remote_head_sha" != "$head_sha" ]; then
					check_fail "local HEAD (${head_sha}) does not match ${remote}/${required_branch} (${remote_head_sha}); pull or push first"
				fi
			fi

			if [ -n "$version" ]; then
				local tags=("$version")
				for dir in ${MIGRATOR_DIRS[@]+"${MIGRATOR_DIRS[@]}"}; do
					tags+=("${dir}/${version}")
				done

				local tag
				for tag in "${tags[@]}"; do
					if git -C "$REPO_ROOT" rev-parse -q --verify "refs/tags/${tag}" >/dev/null 2>&1; then
						check_fail "tag '${tag}' already exists locally"
					fi
				done

				if [ "$has_remote" -eq 1 ]; then
					local remote_tags
					if ! remote_tags="$(git -C "$REPO_ROOT" ls-remote --tags "$remote" 2>/dev/null | awk '{ print $2 }')"; then
						check_fail "failed to query remote '${remote}' for tags"
					elif [ -n "$remote_tags" ]; then
						for tag in "${tags[@]}"; do
							if printf '%s\n' "$remote_tags" | grep -Fqx "refs/tags/${tag}"; then
								check_fail "tag '${tag}' already exists on remote '${remote}'"
							fi
						done
					fi
				fi
			fi
		fi
	fi

	if [ "$errors" -gt 0 ]; then
		die "${errors} consistency check(s) failed"
	fi
	info "OK: ${version} (${root_mod} + ${#MIGRATOR_DIRS[@]} migrators)"
}

cmd_tidy() {
	if [ "$#" -ne 0 ]; then
		die "tidy takes no arguments"
	fi
	command -v go >/dev/null 2>&1 || die "go command not found in PATH"

	local go_version
	go_version="$(read_go_directive "${REPO_ROOT}/go.mod")" || die "could not read go directive from root go.mod"

	discover_migrators
	if [ "${#MIGRATOR_DIRS[@]}" -eq 0 ]; then
		die "no migrator modules found matching migrators/*/go.mod"
	fi

	info "Tidying root module (go ${go_version})..."
	(cd "$REPO_ROOT" && go mod tidy -go="$go_version" -compat="$go_version")

	local dir
	for dir in "${MIGRATOR_DIRS[@]}"; do
		info "Tidying ${dir}..."
		(cd "${REPO_ROOT}/${dir}" && go mod tidy -go="$go_version" -compat="$go_version")
	done

	if [ -f "${REPO_ROOT}/go.work.sum" ]; then
		info "Removing go.work.sum..."
		rm -f "${REPO_ROOT}/go.work.sum"
	fi

	if [ -f "${REPO_ROOT}/go.work" ]; then
		info "Running go work sync..."
		(cd "$REPO_ROOT" && go work sync)
	fi

	info "Re-tidying root module..."
	(cd "$REPO_ROOT" && go mod tidy -go="$go_version" -compat="$go_version")
	for dir in "${MIGRATOR_DIRS[@]}"; do
		info "Re-tidying ${dir}..."
		(cd "${REPO_ROOT}/${dir}" && go mod tidy -go="$go_version" -compat="$go_version")
	done
	info "Done tidying root and ${#MIGRATOR_DIRS[@]} migrator modules."
}

update_gomod_require() {
	local gomod="$1"
	local target_mod="$2"
	local new_version="$3"
	command -v go >/dev/null 2>&1 || die "go command not found in PATH"
	go mod edit -require="${target_mod}@${new_version}" "$gomod"
}

update_readme_badge() {
	local readme="$1"
	local new_version="$2"
	local tmp
	tmp="$(mktemp "${readme}.tmp.XXXXXX")"

	if ! awk -v ver="$new_version" '
		BEGIN {
			prefix = "https://badgers.space/badge/latest%20version/"
			plen = length(prefix)
			updated = 0
		}
		{
			pos = index($0, prefix)
			if (pos > 0 && !updated) {
				before = substr($0, 1, pos + plen - 1)
				rest = substr($0, pos + plen)
				slash = index(rest, "/")
				if (slash > 1) {
					print before ver substr(rest, slash)
					updated = 1
					next
				}
			}
			print
		}
		END {
			if (!updated) exit 1
		}
	' "$readme" > "$tmp"; then
		rm -f "$tmp"
		return 1
	fi

	cat "$tmp" > "$readme"
	rm -f "$tmp"
}

cmd_prepare() {
	local no_tidy=0
	local allow_dirty=0
	local args=()

	while [ "$#" -gt 0 ]; do
		case "$1" in
			--no-tidy)
				no_tidy=1
				shift
				;;
			--allow-dirty)
				allow_dirty=1
				shift
				;;
			--*)
				die "unknown option for prepare: $1"
				;;
			*)
				args+=("$1")
				shift
				;;
		esac
	done

	if [ "${#args[@]}" -ne 1 ]; then
		die "usage: scripts/release.sh prepare [--no-tidy] [--allow-dirty] <version>"
	fi
	local new_version="${args[0]}"
	if ! is_valid_semver "$new_version"; then
		die "invalid version '${new_version}' (expected vX.Y.Z[-pre])"
	fi

	local old_version
	old_version="$(read_version_file)"
	if [ "$new_version" = "$old_version" ]; then
		die "new version '${new_version}' is the same as current VERSION ('${old_version}')"
	fi

	local root_mod
	root_mod="$(read_gomod_module "${REPO_ROOT}/go.mod")" || die "failed to read module path from go.mod"

	discover_migrators
	if [ "${#MIGRATOR_DIRS[@]}" -eq 0 ]; then
		die "no migrator modules found matching migrators/*/go.mod"
	fi

	# Preflight validation before mutating any file.
	if git -C "$REPO_ROOT" rev-parse --git-dir >/dev/null 2>&1; then
		if [ "$allow_dirty" -ne 1 ]; then
			local dirty
			dirty="$(git -C "$REPO_ROOT" status --porcelain)"
			if [ -n "$dirty" ]; then
				die "working tree is not clean; commit or stash changes first (or pass --allow-dirty)"
			fi
		fi

		local tags=("$new_version")
		local dir
		for dir in "${MIGRATOR_DIRS[@]}"; do
			tags+=("${dir}/${new_version}")
		done

		local tag
		for tag in "${tags[@]}"; do
			if git -C "$REPO_ROOT" rev-parse -q --verify "refs/tags/${tag}" >/dev/null 2>&1; then
				die "tag '${tag}' already exists locally"
			fi
		done

		if git -C "$REPO_ROOT" remote get-url origin >/dev/null 2>&1; then
			local remote_tags
			if ! remote_tags="$(git -C "$REPO_ROOT" ls-remote --tags origin 2>/dev/null | awk '{ print $2 }')"; then
				die "failed to query remote 'origin' for tags"
			fi
			if [ -n "$remote_tags" ]; then
				for tag in "${tags[@]}"; do
					if printf '%s\n' "$remote_tags" | grep -Fqx "refs/tags/${tag}"; then
						die "tag '${tag}' already exists on remote 'origin'"
					fi
				done
			fi
		fi
	fi

	local readme="${REPO_ROOT}/README.md"
	if [ -f "$readme" ]; then
		if ! read_readme_badge_version "$readme" >/dev/null; then
			die "README.md exists but latest version badge URL was not found"
		fi
	fi

	local dir gomod req_info
	for dir in "${MIGRATOR_DIRS[@]}"; do
		gomod="${REPO_ROOT}/${dir}/go.mod"
		if ! req_info="$(read_gomod_require "$gomod" "$root_mod")"; then
			die "${dir}/go.mod is missing require for '${root_mod}'"
		fi
		case "$req_info" in
			*" indirect")
				die "${dir}/go.mod require for '${root_mod}' must not be indirect"
				;;
		esac
	done

	info "Preparing release ${old_version} -> ${new_version}"

	# 1. Update VERSION
	printf '%s\n' "$new_version" > "${REPO_ROOT}/VERSION"
	info "  updated VERSION"

	# 2. Update README.md badge
	if [ -f "$readme" ]; then
		update_readme_badge "$readme" "$new_version" || die "failed to update README.md badge"
		info "  updated README.md"
	fi

	# 3. Update migrator go.mod requirements
	for dir in "${MIGRATOR_DIRS[@]}"; do
		gomod="${REPO_ROOT}/${dir}/go.mod"
		update_gomod_require "$gomod" "$root_mod" "$new_version" || die "failed to update ${dir}/go.mod"
		info "  updated ${dir}/go.mod"
	done

	# 4. Insert CHANGELOG.md stub if absent
	local changelog="${REPO_ROOT}/CHANGELOG.md"
	if [ -f "$changelog" ]; then
		if ! changelog_has_heading "$changelog" "$new_version"; then
			local today
			today="$(date -u +%Y-%m-%d)"
			insert_changelog_stub "$changelog" "$new_version" "$today"
			info "  inserted CHANGELOG.md stub for ${new_version}"
		fi
	fi

	# 5. Run tidy unless --no-tidy
	if [ "$no_tidy" -ne 1 ]; then
		cmd_tidy
	fi

	# 6. Confirm repository consistency
	cmd_check

	# 7. Print commits since last tag
	if git -C "$REPO_ROOT" rev-parse --git-dir >/dev/null 2>&1; then
		local last_tag
		last_tag="$(git -C "$REPO_ROOT" describe --tags --abbrev=0 --match 'v[0-9]*' 2>/dev/null || true)"
		info ""
		if [ -n "$last_tag" ]; then
			info "Commits since ${last_tag}:"
			git -C "$REPO_ROOT" log --oneline "${last_tag}..HEAD" || true
		else
			info "Commits:"
			git -C "$REPO_ROOT" log --oneline -n 20 || true
		fi
	fi

	cat <<EOF

Next steps:
  1. Fill in the CHANGELOG.md section for ${new_version} (remove any <!-- TODO: --> comments)
  2. Review 'git diff', commit on a branch, open a PR, and wait for CI
  3. Merge to main, pull, and run: scripts/release.sh publish
EOF
}

validate_goproxy_config() {
	local retries="$1"
	local delay="$2"
	local timeout="$3"
	local require_curl="${4:-0}"
	is_pos_int "$retries" || die "GOPROXY_RETRIES/--retries must be a positive integer (got '${retries}')"
	is_nonneg_int "$delay" || die "GOPROXY_RETRY_DELAY/--delay must be a non-negative integer (got '${delay}')"
	is_pos_int "$timeout" || die "GOPROXY_TIMEOUT/--timeout must be a positive integer (got '${timeout}')"
	if [ "$require_curl" -eq 1 ]; then
		command -v curl >/dev/null 2>&1 || die "curl command not found in PATH"
	fi
}

run_goproxy_warm() {
	local version="$1"
	local retries="$2"
	local delay="$3"
	local dry_run="${4:-0}"
	local timeout="${5:-${GOPROXY_TIMEOUT:-30}}"
	local base_url="${GOPROXY_BASE_URL:-https://proxy.golang.org}"
	base_url="${base_url%/}"

	local require_curl=1
	if [ "$dry_run" -eq 1 ]; then
		require_curl=0
	fi
	validate_goproxy_config "$retries" "$delay" "$timeout" "$require_curl"

	local root_mod
	root_mod="$(read_gomod_module "${REPO_ROOT}/go.mod")" || die "failed to read module path from go.mod"
	discover_migrators

	local ordered_mods=("$root_mod")
	local dir mod
	for dir in ${MIGRATOR_DIRS[@]+"${MIGRATOR_DIRS[@]}"}; do
		mod="$(read_gomod_module "${REPO_ROOT}/${dir}/go.mod")" || die "failed to read module path from ${dir}/go.mod"
		ordered_mods+=("$mod")
	done

	local attempt ok url ext
	for mod in "${ordered_mods[@]}"; do
		for ext in info mod zip; do
			url="${base_url}/${mod}/@v/${version}.${ext}"
			if [ "$dry_run" -eq 1 ]; then
				info "DRY RUN: curl -fsSL --max-time ${timeout} ${url}"
				continue
			fi
			attempt=1
			ok=0
			while [ "$attempt" -le "$retries" ]; do
				info "Warming ${base_url}: ${mod}@${version} (${ext}, attempt ${attempt}/${retries})"
				if curl -fsSL --max-time "$timeout" "$url" >/dev/null; then
					ok=1
					break
				fi
				if [ "$attempt" -lt "$retries" ]; then
					sleep "$delay"
				fi
				attempt=$((attempt + 1))
			done
			if [ "$ok" -ne 1 ]; then
				die "failed to warm ${url} after ${retries} attempt(s)"
			fi
		done
	done
}

cmd_goproxy() {
	local retries="${GOPROXY_RETRIES:-5}"
	local delay="${GOPROXY_RETRY_DELAY:-2}"
	local timeout="${GOPROXY_TIMEOUT:-30}"
	local dry_run=0
	local args=()

	while [ "$#" -gt 0 ]; do
		case "$1" in
			--dry-run)
				dry_run=1
				shift
				;;
			--retries)
				[ "$#" -ge 2 ] || die "--retries requires a value"
				retries="$2"
				shift 2
				;;
			--delay)
				[ "$#" -ge 2 ] || die "--delay requires a value"
				delay="$2"
				shift 2
				;;
			--timeout)
				[ "$#" -ge 2 ] || die "--timeout requires a value"
				timeout="$2"
				shift 2
				;;
			--*)
				die "unknown option for goproxy: $1"
				;;
			*)
				args+=("$1")
				shift
				;;
		esac
	done

	validate_goproxy_config "$retries" "$delay" "$timeout" 0

	local version
	version="$(resolve_version_arg ${args[@]+"${args[@]}"})"
	run_goproxy_warm "$version" "$retries" "$delay" "$dry_run" "$timeout"
}

cmd_publish() {
	local remote="origin"
	local required_branch="main"
	local skip_goproxy=0
	local dry_run=0
	local args=()

	while [ "$#" -gt 0 ]; do
		case "$1" in
			--remote)
				[ "$#" -ge 2 ] || die "--remote requires a value"
				remote="$2"
				shift 2
				;;
			--branch)
				[ "$#" -ge 2 ] || die "--branch requires a value"
				required_branch="$2"
				shift 2
				;;
			--skip-goproxy)
				skip_goproxy=1
				shift
				;;
			--dry-run)
				dry_run=1
				shift
				;;
			--*)
				die "unknown option for publish: $1"
				;;
			*)
				args+=("$1")
				shift
				;;
		esac
	done

	local current_version
	current_version="$(read_version_file)"
	local version
	version="$(resolve_version_arg ${args[@]+"${args[@]}"})"
	if [ "$version" != "$current_version" ]; then
		die "requested version '${version}' does not match VERSION ('${current_version}')"
	fi

	local retries="${GOPROXY_RETRIES:-5}"
	local delay="${GOPROXY_RETRY_DELAY:-2}"
	local timeout="${GOPROXY_TIMEOUT:-30}"
	if [ "$skip_goproxy" -ne 1 ]; then
		local require_curl=1
		if [ "$dry_run" -eq 1 ]; then
			require_curl=0
		fi
		validate_goproxy_config "$retries" "$delay" "$timeout" "$require_curl"
	fi

	# 1. Delegate all preflight checks to check --publish
	cmd_check --publish --remote "$remote" --branch "$required_branch"

	# 2. Build tag list for tagging/pushing
	discover_migrators
	local tags=("$version")
	local dir
	for dir in "${MIGRATOR_DIRS[@]}"; do
		tags+=("${dir}/${version}")
	done
	local head_sha
	head_sha="$(git -C "$REPO_ROOT" rev-parse HEAD)"
	local tag
	if [ "$dry_run" -eq 1 ]; then
		info "DRY RUN: would create annotated tags at ${head_sha}:"
		for tag in "${tags[@]}"; do
			info "  ${tag}"
		done
		info "DRY RUN: would run atomic push to '${remote}'"
		if [ "$skip_goproxy" -eq 1 ]; then
			info "DRY RUN: would skip proxy.golang.org warming"
		else
			info "DRY RUN: would warm proxy.golang.org (root first, then ${#MIGRATOR_DIRS[@]} migrators)"
		fi
		return 0
	fi

	# 6. Create annotated tags (roll back newly created tags if tagging fails mid-way)
	local created_tags=()
	for tag in "${tags[@]}"; do
		if ! git -C "$REPO_ROOT" tag -a "$tag" -m "Release ${tag}"; then
			local rollback_tag
			for rollback_tag in ${created_tags[@]+"${created_tags[@]}"}; do
				git -C "$REPO_ROOT" tag -d "$rollback_tag" >/dev/null 2>&1 || true
			done
			die "failed to create annotated tag '${tag}'; rolled back newly created tags"
		fi
		created_tags+=("$tag")
		info "Created annotated tag ${tag}"
	done

	# 7. Atomically push all tags
	local push_refs=()
	for tag in "${tags[@]}"; do
		push_refs+=("refs/tags/${tag}")
	done
	info "Pushing ${#tags[@]} tags atomically to '${remote}'..."
	if ! git -C "$REPO_ROOT" push --atomic "$remote" "${push_refs[@]}"; then
		die "atomic push failed; local tags remain for inspection (to remove: git tag -d ${tags[*]})"
	fi

	# 8. Ordered proxy.golang.org warming
	if [ "$skip_goproxy" -eq 1 ]; then
		info "Skipping proxy.golang.org warming (--skip-goproxy)."
		return 0
	fi
	run_goproxy_warm "$version" "$retries" "$delay" 0 "$timeout"
	info "Published ${version} (${#tags[@]} tags pushed and warmed)."
}

main() {
	if [ "$#" -eq 0 ]; then
		usage >&2
		exit 1
	fi
	local cmd="$1"
	shift
	case "$cmd" in
		modules) cmd_modules "$@" ;;
		tags) cmd_tags "$@" ;;
		check) cmd_check "$@" ;;
		tidy) cmd_tidy "$@" ;;
		prepare) cmd_prepare "$@" ;;
		publish) cmd_publish "$@" ;;
		goproxy) cmd_goproxy "$@" ;;
		help|-h|--help) usage ;;
		*)
			printf 'error: unknown command: %s\n\n' "$cmd" >&2
			usage >&2
			exit 1
			;;
	esac
}

main "$@"
