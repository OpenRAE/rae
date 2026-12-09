#!/usr/bin/env bash
# Generate reference entries from the implemented consumer API in the Go model.
set -euo pipefail
output=$1
model=implementations/architecture.json
module_dir=implementations/go
export GOTOOLCHAIN=local GOWORK=off GOENV=off GOPROXY=off GOFLAGS=-mod=readonly
export GOOS=linux GOARCH=amd64 CGO_ENABLED=0

module=$(jq -er --arg dir "$module_dir" '.modules[] | select(.dir == $dir).path' "$model")
[[ "$module" == github.com/OpenRAE/rae/implementations/go ]]
inventory=$(jq -er --arg dir "$module_dir" '
    [.packages[] | select(.api["linux-amd64"] or .api_files["linux-amd64"]) | .dir] as $built
    | .consumer_api.packages[]
    | select(($dir + "/" + .path) as $p | $built | index($p))
    | [.owner, .path, (.symbols | join(","))] | @tsv
' "$model")

# Resolve each component before allowing Go doc to scan the package.
check_sources() {
    local directory="$module_dir" part
    local -a components
    IFS=/ read -ra components <<< "$1"
    for part in "${components[@]}"; do
        directory="$directory/$part"
        [[ -d "$directory" && ! -L "$directory" ]]
    done
    [[ -z $(find "$directory" -maxdepth 1 -name '*.go' ! -type f -print -quit) ]]
}

[[ ! -L implementations && ! -L "$module_dir" && ! -L "$module_dir/go.mod" ]]
while IFS=$'\t' read -r owner package symbols; do
    [[ "$owner" =~ ^(rae|runtime)$ && "$package" =~ ^[a-z][a-z0-9]*(/[a-z][a-z0-9]*)*$ ]]
    [[ "/$package/" != *"/internal/"* ]]
    check_sources "$package"
    case "$package" in
        sdl|sdl/module) topic=sdl ;;
        sdl/*) topic=sdl-semantics ;;
        processor/analysis|processor/comparison) topic=processor-semantics ;;
        processor|processor/*) topic=processor ;;
        runtime/*) topic=runtime ;;
        command/*) topic=cli ;;
        base/*|contract/*|backend|backend/*|conformance) topic=contracts ;;
        *) printf 'No documentation topic for %s.\n' "$package" >&2; exit 1 ;;
    esac
    page="$output/$topic.md"
    [[ -f "$page" ]]
    {
        printf "\n## \`%s/%s\`\n" "$module" "$package"
        IFS=, read -ra declarations <<< "$symbols"
        for symbol in "${declarations[@]}"; do
            [[ "$symbol" =~ ^[A-Z][A-Za-z0-9_]*(\.[A-Z][A-Za-z0-9_]*)?$ ]]
            printf "\n### \`%s\` {#%s-%s-%s}\n\n" "$symbol" "$owner" "${package//\//-}" "$symbol"
            go -C "$module_dir" doc -c "$module/$package" "$symbol" | sed 's/^/    /'
            printf '\n'
        done
    } >> "$page"
done <<< "$inventory"
