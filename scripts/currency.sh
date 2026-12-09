#!/usr/bin/env bash
# currency reports every dependency, toolchain, and pin that trails its latest
# release, one line each, a pin the HOLDS list names as held with its reason, and
# exits non-zero when it reports any that is not held. It reads the network and
# writes nothing. Run it through `mise run currency`. The actions it checks are
# those of the project root's workflows and, when the repository nests the project
# in a subdirectory, of the git top-level's. An image pin is a compose or CI image:
# line, a compose service's Dockerfile FROM line, or one of the root Dockerfile's
# image pins, compared with the highest release tag as the rolling currency
# principle defines one; the root Dockerfile's release pins are compared as
# scripts/dockerfile-pins.sh defines them, and scripts/holds.sh reads the HOLDS
# list.
#
# Each scan captures its command's output in a variable before reading it, so
# under set -e a scan command that fails (a go list missing a go.sum entry)
# fails currency instead of reporting nothing.
# See architecture/principles/rolling-currency.md
set -euo pipefail
cd "$MISE_PROJECT_ROOT"
source scripts/dockerfile-pins.sh
source scripts/holds.sh
export GOWORK=off

stale=0
report() {
	local where=$1 item=$2 pin=$3 latest=$4 reason
	reason=$(held "$item" "$pin")
	if [ -n "$reason" ]; then
		echo "$where: $item $pin -> $latest held: $reason"
	else
		echo "$where: $item $pin -> $latest"
		stale=1
	fi
}

matches() {
	local pattern=$1 file
	local files=()
	shift
	for file in "$@"; do
		if [ -e "$file" ]; then files+=("$file"); fi
	done
	[ ${#files[@]} -gt 0 ] || return 0
	grep -ho "$pattern" "${files[@]}" || [ $? -eq 1 ]
}

report_outdated_requirements() {
	local mod=$1 updates path pin latest
	updates=$(cd "$mod" && go list -m -u -f \
		'{{if and (not .Main) (not .Indirect) .Update}}{{.Path}} {{.Version}} {{.Update.Version}}{{end}}' all)
	while read -r path pin latest; do
		if [ -n "$path" ]; then
			report "$mod/go.mod" "$path" "$pin" "$latest"
		fi
	done <<<"$updates"
}

report_outdated_go_directive() {
	local mod=$1 go_minor=$2 directive
	directive=$(cd "$mod" && go mod edit -json | jq -r .Go | cut -d. -f1,2)
	[ "$directive" = "$go_minor" ] || report "$mod/go.mod" go "$directive" "$go_minor"
}

report_outdated_mise_tools() {
	local outdated tool pin latest
	outdated=$(mise outdated --bump --local --json |
		jq -r 'to_entries[] | "\(.key) \(.value.requested) \(.value.bump)"')
	while read -r tool pin latest; do
		if [ -n "$tool" ]; then
			report mise.toml "$tool" "$pin" "$latest"
		fi
	done <<<"$outdated"
}

workflow_files() {
	local root top
	root=$(pwd -P) || return
	top=$(git rev-parse --show-toplevel 2>/dev/null || echo "$root")
	printf '%s\n' "$root"/.github/workflows/*.yml
	if [ "$top" != "$root" ]; then
		printf '%s\n' "$top"/.github/workflows/*.yml
	fi
}

report_outdated_actions() {
	local workflows=("$@") actions uses action pin repo latest
	actions=$(matches 'uses: *[^ ]*@[^ ]*' "${workflows[@]}" | sed 's/uses: *//' | sort -u)
	for uses in $actions; do
		action=${uses%@*}
		pin=${uses#*@}
		repo=$(echo "$action" | cut -d/ -f1,2)
		latest=$(gh api "repos/$repo/releases/latest" --jq .tag_name)
		[ "$pin" = "$latest" ] || report .github/workflows "$action" "$pin" "$latest"
	done
}

report_outdated_image() {
	local where=$1 ref=$2 image pin latest
	image=${ref%:*}
	pin=${ref##*:}
	latest=$(latest_tag "$image" "$pin")
	[ "$pin" = "$latest" ] || report "$where" "$image" "$pin" "$latest"
}

report_outdated_image_lines() {
	local workflows=("$@") images ref
	images=$(matches '^ *image: *[^ ]*' compose.yml compose/*.yml "${workflows[@]}" |
		sed 's/^ *image: *//' | tr -d "\"'" | sort -u)
	for ref in $images; do
		report_outdated_image images "$ref"
	done
}

report_outdated_dockerfiles() {
	local dockerfile ref
	for dockerfile in compose/*/Dockerfile; do
		if [ -e "$dockerfile" ]; then
			ref=$(sed -n 's/^FROM  *\([^ ]*\).*/\1/p' "$dockerfile" | head -n1)
			report_outdated_image "$dockerfile" "$ref"
		fi
	done
}

report_outdated_root_dockerfile() {
	local images ref pins name repo prefix pin latest
	[ -e Dockerfile ] || return 0
	images=$(dockerfile_images Dockerfile)
	for ref in $images; do
		report_outdated_image Dockerfile "$ref"
	done
	pins=$(release_pins)
	while read -r name repo prefix; do
		pin=$(dockerfile_arg Dockerfile "$name")
		latest=$(latest_release "$repo" "$prefix")
		[ "$pin" = "$latest" ] || report Dockerfile "ARG $name" "$pin" "$latest"
	done <<<"$pins"
}

go_minor=$(mise latest go | cut -d. -f1,2)
for mod in $GO_MODULES; do
	report_outdated_requirements "$mod"
	report_outdated_go_directive "$mod" "$go_minor"
done
report_outdated_mise_tools
workflow_list=$(workflow_files)
mapfile -t workflows <<<"$workflow_list"
report_outdated_actions "${workflows[@]}"
report_outdated_image_lines "${workflows[@]}"
report_outdated_dockerfiles
report_outdated_root_dockerfile
exit "$stale"
