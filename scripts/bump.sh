#!/bin/sh
# Tags the next version on master and pushes the tag, which makes
# .github/workflows/release.yml test, build and publish it.
# Usage: scripts/bump.sh major|minor|patch
set -eu

fail() {
  echo "$1" >&2
  exit 1
}

git fetch --quiet --tags origin master

latest=$(git tag --list 'v*' --sort=-v:refname | grep -E '^v[0-9]+\.[0-9]+\.[0-9]+$' | head -n 1)
[ -n "$latest" ] || latest=v0.0.0
IFS=. read -r major minor patch <<EOF
${latest#v}
EOF

case "${1:-}" in
  major) next="v$((major + 1)).0.0" ;;
  minor) next="v$major.$((minor + 1)).0" ;;
  patch) next="v$major.$minor.$((patch + 1))" ;;
  *) fail "The latest version is $latest. Usage: task bump:major, bump:minor or bump:patch" ;;
esac

[ -z "$(git status --porcelain --untracked-files=no)" ] || fail "There are uncommitted changes."
[ "$(git rev-parse HEAD)" = "$(git rev-parse origin/master)" ] ||
  fail "This is not the latest master. Run: git switch master && git pull"

range=HEAD
[ "$latest" = v0.0.0 ] || range="$latest..HEAD"
[ -n "$(git log --format=%h "$range")" ] || fail "Nothing has changed since $latest."

echo "Changes since $latest:"
git --no-pager log --no-merges --format='  %h %s' "$range"
printf 'Release %s? This publishes it. y / n ' "$next"
read -r answer || answer=
[ "$answer" = y ] || fail "Nothing was released."

git tag "$next"
if ! git push --quiet origin "refs/tags/$next"; then
  git tag -d "$next" >/dev/null
  fail "The tag could not be pushed. Nothing was released."
fi
echo "Pushed $next. Progress: gh run watch"
