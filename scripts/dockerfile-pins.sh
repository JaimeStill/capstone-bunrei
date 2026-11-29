# dockerfile-pins.sh defines the root Dockerfile's pins and the latest release of each, for
# scripts/currency.sh to report and mise-tasks/upgrade to move; both source it. An image pin is a
# FROM line's or a COPY --from line's image:tag, its latest the highest release tag carrying its
# variant suffix. A release pin is an ARG default, its latest the highest semantic version among
# its source repository's tags under the pin's tag prefix, read through gh; release_pins names
# each one's ARG, repository, and tag prefix, - for none.
# See architecture/principles/rolling-currency.md

release_pins() {
	cat <<-'EOF'
		SEVENZIP_VERSION ip7z/7zip -
		DOCPROC_OOXML_VERSION standards-lab/docproc tools/ooxml/v
		DOCPROC_MAIL_VERSION standards-lab/docproc tools/mail/v
		DOCPROC_ONENOTE_VERSION standards-lab/docproc tools/onenote/v
	EOF
}

latest_tag() {
	local image=$1 pin=$2 suffix pattern tags latest
	suffix=${pin#"${pin%%[!0-9.]*}"}
	pattern="^[0-9]+(\.[0-9]+)+${suffix//./\\.}\$"
	tags=$(crane ls "$image") || return
	latest=$(grep -E "$pattern" <<<"$tags" | sed "s/${suffix}\$//" | sort -V | tail -n1) || return
	echo "$latest$suffix"
}

latest_release() {
	local repo=$1 prefix=$2 refs latest
	[ "$prefix" != - ] || prefix=
	refs=$(gh api --paginate "repos/$repo/git/matching-refs/tags/$prefix" --jq '.[].ref') || return
	latest=$(sed "s|^refs/tags/$prefix||" <<<"$refs" | grep -E '^[0-9]+(\.[0-9]+)+$' | sort -V | tail -n1) || return
	echo "$latest"
}

dockerfile_images() {
	sed -n -e 's/^FROM  *\(--platform=[^ ]*  *\)\{0,1\}\([^ ]*:[^ ]*\).*/\2/p' \
		-e 's/^COPY  *--from=\([^ ]*:[^ ]*\) .*/\1/p' "$1" | sort -u
}

dockerfile_arg() {
	sed -n "s/^ARG $2=\(.*\)/\1/p" "$1"
}
