# holds.sh defines held, for scripts/currency.sh and mise-tasks/upgrade to source: held <item> <pin>
# prints the reason the HOLDS list of mise.toml's [env] gives for holding the item at that pin, and
# nothing when the list doesn't name the two together. The list holds one `<item> <pin>: <reason>`
# line for each held pin, the item named as the currency report names it.
# See architecture/principles/rolling-currency.md

held() {
	local key="$1 $2: " line
	while IFS= read -r line; do
		if [[ $line == "$key"* ]]; then
			echo "${line#"$key"}"
			return
		fi
	done <<<"${HOLDS:-}"
}
