#!/usr/bin/env bash
# Print the services whose image must be rebuilt, as a JSON array (for example ["ui"]).
#
# A service is rebuilt when a file it is built from changed since the commit that built the image
# it runs now. That commit is the newTag in the kustomization. Comparing with the running tag
# (not with the previous push) keeps a change from being lost after a failed run or a push that
# holds several commits. An unknown tag, or FORCE_ALL=true, rebuilds the service.
#
# usage: changed-services.sh [target-ref] [kustomization-file]
# OUTPUT=matrix prints a build matrix, {"include":[{service,context,dockerfile}]}, with only those services.
set -euo pipefail

target="${1:-HEAD}"
kustomization="${2:-deploy/k8s/kustomization.yaml}"

# The paths that a service's image is built from.
inputs() {
  case "$1" in
    # docker/Dockerfile.app copies the whole context, so list what the build does not read:
    # .dockerignore drops .github/ and frontend/, and no build step or go:embed reads deploy/
    # or helm/. A path that is new to the repository is built, not skipped.
    app) echo ". :(exclude).github :(exclude)deploy :(exclude)frontend :(exclude)helm" ;;
    docreader) echo "docreader packages docker/Dockerfile.docreader .dockerignore" ;;
    # The workflow passes the commit that this script prints as VITE_FRONTEND_COMMIT.
    ui) echo "frontend scripts/get_version.sh" ;;
  esac
}

# Docker build context and Dockerfile of a service.
build_spec() {
  case "$1" in
    app) echo ". ./docker/Dockerfile.app" ;;
    docreader) echo ". ./docker/Dockerfile.docreader" ;;
    ui) echo "./frontend ./frontend/Dockerfile" ;;
  esac
}

current_tag() {
  # The newTag line follows the "name:" line of the image.
  awk -v svc="weknora-$1" '$0 ~ "name: .*" svc "$" {getline; gsub(/.*newTag: *"?|"? *$/, ""); print; exit}' "$kustomization"
}

services=()
for svc in app docreader ui; do
  if [ "${FORCE_ALL:-false}" = "true" ]; then services+=("$svc"); continue; fi
  tag="$(current_tag "$svc")"
  # shellcheck disable=SC2046
  if [ -z "$tag" ] || ! git cat-file -e "${tag}^{commit}" 2>/dev/null; then
    services+=("$svc")
  elif ! git diff --quiet "$tag" "$target" -- $(inputs "$svc"); then
    services+=("$svc")
  fi
done

if [ "${OUTPUT:-services}" = "matrix" ]; then
  for svc in ${services[@]+"${services[@]}"}; do
    read -r context dockerfile <<<"$(build_spec "$svc")"
    jq -nc --arg s "$svc" --arg c "$context" --arg d "$dockerfile" '{service: $s, context: $c, dockerfile: $d}'
  done | jq -sc '{include: .}'
elif [ "${#services[@]}" -eq 0 ]; then
  echo "[]"
else
  printf '%s\n' "${services[@]}" | jq -R . | jq -sc .
fi
