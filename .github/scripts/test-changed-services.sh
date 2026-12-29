#!/usr/bin/env bash
# Run changed-services.sh in a temporary repository and compare the services it prints.
#
# usage: test-changed-services.sh
set -euo pipefail

script="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/changed-services.sh"
repo="$(mktemp -d)"
trap 'rm -rf "$repo"' EXIT
cd "$repo"
git init -q
git config user.name test
git config user.email test@example.invalid
git config commit.gpgsign false
git config core.hooksPath /dev/null

kustomization=deploy/k8s/kustomization.yaml

set_tags() {
  local svc
  mkdir -p deploy/k8s
  {
    echo "images:"
    for svc in app docreader ui; do
      printf '  - name: ghcr.io/kevinle128/weknora-%s\n    newTag: "%s"\n' "$svc" "$1"
    done
  } >"$kustomization"
}

# Append to each path and commit all of them.
change() {
  local path
  for path in "$@"; do
    mkdir -p "$(dirname "$path")"
    echo changed >>"$path"
  done
  git add -A
  git commit -qm "change $*"
}

set_tags 0000000
change README.md
base="$(git rev-parse --short HEAD)"

# Start each case from the base commit, with every image built from it.
start() {
  git reset -q --hard "$base"
  set_tags "$base"
}

failed=0
expect() {
  local name="$1" want="$2" got
  if got="$("$script" 2>&1)" && [ "$got" = "$want" ]; then
    echo "ok   $name"
  else
    echo "FAIL $name: want $want, got $got"
    failed=1
  fi
}

all='["app","docreader","ui"]'

start
set_tags 0000000
expect "an unknown tag builds every image" "$all"

start
git add -A && git commit -qm "set tags"
expect "a tag commit builds nothing" '[]'

start
change deploy/k8s/app.yaml .github/workflows/x.yml helm/values.yaml
expect "manifests, CI and chart files build nothing" '[]'

start
change frontend/src/x
expect "a frontend change builds the UI" '["ui"]'

start
change docreader/x.py
expect "a docreader change builds docreader and the app, which imports its client" '["app","docreader"]'

start
change internal/x.go
expect "a Go change builds the app" '["app"]'

start
change packages/x.zip
expect "a docreader package change builds docreader and the app" '["app","docreader"]'

start
change docker/Dockerfile.docreader
expect "a docreader Dockerfile change builds docreader and the app" '["app","docreader"]'

start
change .dockerignore
expect "a .dockerignore change builds the images that use it" '["app","docreader"]'

start
change new-directory/x
expect "an unknown path builds the app" '["app"]'

start
change scripts/get_version.sh
expect "a change of scripts/get_version.sh builds the app and the UI" '["app","ui"]'

start
change internal/x.go
change frontend/src/x
expect "changes of a failed earlier run are found" '["app","ui"]'

start
FORCE_ALL=true expect "FORCE_ALL builds every image" "$all"

start
change frontend/src/x
OUTPUT=matrix expect "the matrix holds the build of each changed image" \
  '{"include":[{"service":"ui","context":"./frontend","dockerfile":"./frontend/Dockerfile"}]}'

start
OUTPUT=matrix expect "the matrix is empty when nothing changed" '{"include":[]}'

exit "$failed"
