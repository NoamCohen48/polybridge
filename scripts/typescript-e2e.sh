#!/usr/bin/env bash
# Run the TypeScript provider through a real Terraform or OpenTofu CLI.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
ENGINE_NAME="${1:-terraform}"
ENGINE="$ROOT/.tools/bin/$ENGINE_NAME"
[[ -x "$ENGINE" ]] || ENGINE="$(command -v "$ENGINE_NAME")"
EXAMPLE="$ROOT/examples/hello-typescript"
DEV="$ROOT/.build/dev"
mkdir -p "$DEV"
(cd "$ROOT" && go build -o "$DEV/polybridge" ./cmd/polybridge)
WORK="$(mktemp -d "$ROOT/.build/typescript-$ENGINE_NAME.XXXXXX")"

export PATH="$DEV:$(dirname "$ENGINE"):$PATH"
export HOME="$WORK/home" XDG_CONFIG_HOME="$WORK/home/.config" XDG_DATA_HOME="$WORK/home/.local/share" XDG_CACHE_HOME="$WORK/home/.cache"
export CHECKPOINT_DISABLE=1 TF_IN_AUTOMATION=1
unset TF_CLI_CONFIG_FILE TF_PLUGIN_CACHE_DIR TF_DATA_DIR POLYBRIDGE_MANIFEST POLYBRIDGE_PLUGIN_DIR POLYBRIDGE_CONFIG_DIR POLYBRIDGE_BIN
mkdir -p "$HOME"
cp "$EXAMPLE/tf/main.tf" "$WORK/"
cd "$WORK"

polybridge init --engine "$ENGINE_NAME" --file "$EXAMPLE/tf/polybridge.providers.yaml" -- -input=false -no-color
"$ENGINE" validate -no-color
"$ENGINE" apply -input=false -auto-approve -no-color

message="$("$ENGINE" output -raw message)"
if [[ "$message" != 'Hello, PolyBridge!' ]]; then
  printf 'Unexpected greeting: %s\n' "$message" >&2
  exit 1
fi

"$ENGINE" plan -input=false -detailed-exitcode -no-color
printf 'TypeScript provider passed on %s\n' "$ENGINE_NAME"
