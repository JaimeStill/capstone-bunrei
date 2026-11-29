#!/usr/bin/env bash
# The check's lints step: lint-context and lint-references at the project root and, when the
# project is nested in a git repository, at its top level. Every lint runs even when another
# fails, and the step fails if any fails anywhere.
# See architecture/standards/go-elemental/principles/release-and-ci.md
set -u
cd "$(dirname "$0")/../.." || exit
root=$(pwd -P)
top=$(git rev-parse --show-toplevel 2>/dev/null || echo "$root")
fail=0
for lint in lint-context lint-references; do
  if ! command -v "$lint" >/dev/null; then
    echo "FAIL: $lint is not on PATH; run mise install" >&2
    fail=1
    continue
  fi
  "$lint" || fail=1
  [ "$top" = "$root" ] || (cd "$top" && "$lint") || fail=1
done
exit "$fail"
