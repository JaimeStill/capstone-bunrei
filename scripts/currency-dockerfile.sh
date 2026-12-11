#!/usr/bin/env bash
# currency-dockerfile reports, or upgrades, each pin of the root Dockerfile that trails its latest
# release, the pins scripts/currency.sh doesn't scan. An image pin is a FROM line's or a COPY --from
# line's image:tag, its latest the highest release tag carrying its variant suffix, read through
# crane. A release pin is an ARG default that release_pins names with its source repository and tag
# prefix, - for none, its latest the highest semantic version among that repository's tags under
# the prefix, read through gh. Both modes run the same scans. report prints one line for each
# trailing pin, a pin the HOLDS list names as held with its reason, and exits 1 when any it reports
# is not held; it reads the network and writes nothing. upgrade moves every trailing pin but a held
# one, printing one line for each. A hold names an image pin by its image and a release pin as
# `ARG <NAME>`, and its item and pin are matched literally. A scan command that fails fails
# currency.
# Run it through `mise run currency` or `mise run upgrade`.
#
# usage: scripts/currency-dockerfile.sh <report|upgrade>
# See architecture/principles/rolling-currency.md
set -euo pipefail
cd "$MISE_PROJECT_ROOT"

if [ $# -ne 1 ] || { [ "$1" != report ] && [ "$1" != upgrade ]; }; then
	echo "usage: scripts/currency-dockerfile.sh <report|upgrade>" >&2
	exit 2
fi
action=$1
dockerfile=Dockerfile

release_pins() {
	cat <<-'EOF'
		SEVENZIP_VERSION ip7z/7zip -
		DOCPROC_OOXML_VERSION standards-lab/docproc tools/ooxml/v
		DOCPROC_MAIL_VERSION standards-lab/docproc tools/mail/v
		DOCPROC_ONENOTE_VERSION standards-lab/docproc tools/onenote/v
	EOF
}

held() {
	local key="$1 $2: " line
	while IFS= read -r line; do
		if [[ $line == "$key"* ]]; then
			echo "${line#"$key"}"
			return
		fi
	done <<<"${HOLDS:-}"
}

escape_regex() {
	# shellcheck disable=SC2001 # a bracket expression, which a ${//} pattern has no escape for
	sed 's/[][\\.*^$|+?(){}#]/\\&/g' <<<"$1"
}

latest_dotted_release_tag() {
	local image=$1 pin=$2 suffix dotted_release_pattern tags latest
	suffix=${pin#"${pin%%[!0-9.]*}"}
	dotted_release_pattern="^[0-9]+(\.[0-9]+)+${suffix//./\\.}\$"
	tags=$(crane ls "$image") || return
	latest=$(grep -E "$dotted_release_pattern" <<<"$tags" | sed "s/${suffix}\$//" | sort -V | tail -n1) || return
	echo "$latest$suffix"
}

latest_release() {
	local repo=$1 prefix=$2 refs latest
	if [ "$prefix" = - ]; then prefix=; fi
	refs=$(gh api --paginate "repos/$repo/git/matching-refs/tags/$prefix" --jq '.[].ref') || return
	latest=$(sed "s|^refs/tags/$prefix||" <<<"$refs" | grep -E '^[0-9]+(\.[0-9]+)+$' | sort -V | tail -n1) || return
	echo "$latest"
}

outdated_images() {
	local images ref image pinned latest
	images=$(sed -n -e 's/^FROM  *\(--platform=[^ ]*  *\)\{0,1\}\([^ ]*:[^ ]*\).*/\2/p' \
		-e 's/^COPY  *--from=\([^ ]*:[^ ]*\) .*/\1/p' "$dockerfile" | sort -u) || return
	for ref in $images; do
		image=${ref%:*}
		pinned=${ref##*:}
		latest=$(latest_dotted_release_tag "$image" "$pinned") || return
		if [ "$pinned" != "$latest" ]; then
			echo "$image $pinned $latest"
		fi
	done
}

outdated_release_pins() {
	local pins arg repo prefix pinned latest
	pins=$(release_pins)
	while read -r arg repo prefix; do
		pinned=$(sed -n "s/^ARG $arg=\(.*\)/\1/p" "$dockerfile") || return
		latest=$(latest_release "$repo" "$prefix") || return
		if [ -z "$pinned" ] || [ -z "$latest" ]; then
			echo "currency-dockerfile: no pin or no release for ARG $arg" >&2
			return 1
		fi
		if [ "$pinned" != "$latest" ]; then
			echo "$arg $pinned $latest"
		fi
	done <<<"$pins"
}

stale=0
trailing() {
	local reason
	reason=$(held "$1" "$2")
	if [ -n "$reason" ]; then
		echo "$dockerfile: $1 $2 -> $3 held: $reason"
	else
		echo "$dockerfile: $1 $2 -> $3"
		stale=1
	fi
}

report() {
	local images releases name pinned latest
	images=$(outdated_images) || return
	releases=$(outdated_release_pins) || return
	while read -r name pinned latest; do
		if [ -n "$name" ]; then trailing "$name" "$pinned" "$latest"; fi
	done <<<"$images"
	while read -r name pinned latest; do
		if [ -n "$name" ]; then trailing "ARG $name" "$pinned" "$latest"; fi
	done <<<"$releases"
}

upgrade() {
	local images releases name pinned latest key
	images=$(outdated_images) || return
	releases=$(outdated_release_pins) || return
	while read -r name pinned latest; do
		if [ -z "$name" ] || [ -n "$(held "$name" "$pinned")" ]; then
			continue
		fi
		echo "upgrade: $dockerfile: $name $pinned -> $latest"
		key=$(escape_regex "$name:$pinned") || return
		sed -i -E -e "s#^(FROM +(--platform=[^ ]+ +)?)$key( |\$)#\\1$name:$latest\\3#" \
			-e "s#^(COPY +--from=)$key( )#\\1$name:$latest\\2#" "$dockerfile"
	done <<<"$images"
	while read -r name pinned latest; do
		if [ -z "$name" ] || [ -n "$(held "ARG $name" "$pinned")" ]; then
			continue
		fi
		echo "upgrade: $dockerfile: ARG $name $pinned -> $latest"
		sed -i "s#^ARG $name=.*#ARG $name=$latest#" "$dockerfile"
	done <<<"$releases"
}

if [ "$action" = report ]; then
	report
	exit "$stale"
fi
upgrade
