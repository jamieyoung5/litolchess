#!/usr/bin/env bash
# Prints the next version tag, given the latest tag and the title of the pull
# request being released. Prints nothing if the title doesn't start with
# MAJOR, MINOR or PATCH, meaning no release.
#
# Accepted title forms (any case): "MINOR: title", "MINOR title", "[MINOR] title".
#
#   next-version.sh v1.2.3 "MINOR: add persistence"  # prints v1.3.0
set -euo pipefail

latest=${1:-v0.0.0}
title=${2:-}

shopt -s nocasematch
if [[ ! $title =~ ^\[?(major|minor|patch)\]?[:[:space:]] ]]; then
    exit 0
fi
bump=$(printf '%s' "${BASH_REMATCH[1]}" | tr '[:upper:]' '[:lower:]')
shopt -u nocasematch

if [[ ! $latest =~ ^v([0-9]+)\.([0-9]+)\.([0-9]+)$ ]]; then
    echo "latest tag '$latest' is not vMAJOR.MINOR.PATCH" >&2
    exit 1
fi
major=${BASH_REMATCH[1]}
minor=${BASH_REMATCH[2]}
patch=${BASH_REMATCH[3]}

case $bump in
    major) major=$((major + 1)); minor=0; patch=0 ;;
    minor) minor=$((minor + 1)); patch=0 ;;
    patch) patch=$((patch + 1)) ;;
esac

echo "v$major.$minor.$patch"
