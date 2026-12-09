#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../.."
root=$PWD
export GOTOOLCHAIN=local GOWORK=off

[[ ! -L docs/_build && ! -L docs/_build/native.lock ]]
mkdir -p docs/_build
exec 9>docs/_build/native.lock
flock -x 9
work=$(mktemp -d "$root/docs/_build/build.XXXXXXXX")
trap 'rm -rf -- "$work"' EXIT

go -C implementations/tooling/go build -mod=readonly -o "$work/" ./cmd/devartifact ./cmd/policycheck
"$work/policycheck" --tool public-docs
hugo=$("$work/devartifact" tool hugo)
vale=$("$work/devartifact" tool vale)
doc_tools=$("$work/devartifact" tool doc-tools)
ste=$("$work/devartifact" tool ste-cli)
ste_config="$(dirname "$doc_tools")/../.ste.yml"

mkdir -p "$work/prose/styles/DocTools"
cp -R styles/RAES styles/config "$work/prose/styles/"
install -m 0644 "$(dirname "$doc_tools")/../vale/DocTools/"*.yml "$work/prose/styles/DocTools/"
cp .vale.ini "$work/prose/.vale.ini"
"$vale" --no-global --config="$work/prose/.vale.ini" --glob='*.md' -- \
    README.md CONTRIBUTING.md CODE_OF_CONDUCT.md GOVERNANCE.md SECURITY.md SUPPORT.md docs/public
"$ste" lint --config "$ste_config" --no-baseline --fail-over 0 -- docs/public/api

site="$work/site"
mkdir -p "$site/content" "$site/static" "$site/data"
[[ ! -L docs/site/hugo.toml && -z $(find docs/site/layouts -type l -print -quit) ]]
cp -R docs/site/layouts docs/site/hugo.toml "$site/"
cp -R docs/public/_static "$site/static/"
revision=$(git rev-parse --verify HEAD)
changes=$(git status --porcelain)
version=$(jq -er '."." | strings | select(test("^[0-9]+\\.[0-9]+\\.[0-9]+([+-][A-Za-z0-9.+-]+)?$"))' .release-please-manifest.json)
jq -cn --arg revision "$revision" --arg version "$version" --arg changes "$changes" \
    '{revision: $revision, version: $version, modified: ($changes != "")}' > "$site/data/build.json"
# Retain the former Sphinx image and download URLs with byte-identical copies.
legacy_download="$site/static/_downloads/33ceaca1f681410287c1ff566e955355"
mkdir -p "$site/static/_images" "$legacy_download"
cp docs/public/_static/raes-ecosystem.svg "$site/static/_images/"
cp docs/public/_static/examples/first-scenario.sdl.yaml "$legacy_download/"

find docs/public -type f -name '*.md' -print0 > "$work/sources"
while IFS= read -r -d '' source; do
    route=${source#docs/public/}
    route=${route%.md}.html
    staged="$site/content/${route%.html}.md"
    case "$route" in
        index.html) staged="$site/content/_index.md" ;;
        */index.html) staged="${staged%index.md}section-index.md" ;;
    esac
    title=$(sed -n 's/^# //p' "$source" | head -n 1 | sed 's/ {#[[:alnum:]_-]*}$//')
    [[ -n "$title" ]]
    mkdir -p "$(dirname "$staged")"
    {
        jq -cn --arg title "$title" --arg route "$route" \
            '{title: $title, url: ("/" + $route), params: {route: $route, public: true}}'
        cat "$source"
    } > "$staged"
done < "$work/sources"

bash docs/site/reference.sh "$site/content/api" "$work/reference-prose"
"$ste" lint --config "$ste_config" --no-baseline --fail-over 0 -- "$work/reference-prose/"*.md
jq -er 'to_entries[] | [(.key + ".html"), .value] | @tsv' docs/public/redirects.json > "$work/redirects"
printf 'genindex.html\tindex.html\npy-modindex.html\tapi/index.html\n' >> "$work/redirects"
mkdir "$site/content/legacy"
while IFS=$'\t' read -r route target; do
    jq -cn --arg route "$route" --arg target "$target" \
        '{url: ("/" + $route), layout: "redirect", params: {target: $target}}' \
        > "$site/content/legacy/${route//\//-}.md"
done < "$work/redirects"
printf '%s\n' '{"title":"Search","url":"/search.html","layout":"search"}' > "$site/content/search.md"

env -i "$hugo" --source "$site" --destination "$work/html" --cacheDir "$work/hugo-cache" --printPathWarnings --panicOnWarning
output="${work#"$root/"}/html"
check=public-docs
if [[ ${1:-} == --check-links ]]; then
    check=public-docs-links
fi
"$work/policycheck" --tool "$check" --output "$output"
rm -rf -- docs/_build/html
mv -- "$work/html" docs/_build/html
