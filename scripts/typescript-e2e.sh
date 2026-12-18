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

expect_file() {
  local got
  got="$(cat note.txt 2>/dev/null || printf '<missing>')"
  if [[ "$got" != "$1" ]]; then
    printf '%s: note.txt is %q, expected %q\n' "$2" "$got" "$1" >&2
    exit 1
  fi
}
apply() { "$ENGINE" apply -input=false -auto-approve -no-color "$@" >/dev/null; }
# plan_exit CODE STEP [ARGS...]: 0 = no changes, 2 = changes pending
plan_exit() {
  local want="$1" step="$2" code=0
  shift 2
  "$ENGINE" plan -input=false -detailed-exitcode -no-color "$@" >/dev/null || code=$?
  if [[ "$code" != "$want" ]]; then
    printf '%s: plan exited %s, expected %s\n' "$step" "$code" "$want" >&2
    exit 1
  fi
}

expect_file 'Hello from TypeScript' create
plan_exit 0 'no-op after create'

apply -var 'content=Updated'
expect_file 'Updated' update
plan_exit 0 'no-op after update' -var 'content=Updated'

printf 'tampered' > note.txt
plan_exit 2 'drift detected' -var 'content=Updated'
apply -var 'content=Updated'
expect_file 'Updated' 'drift repaired'

rm note.txt
plan_exit 2 'deleted outside Terraform' -var 'content=Updated'
apply -var 'content=Updated'
expect_file 'Updated' recreate

"$ENGINE" destroy -input=false -auto-approve -no-color -var 'content=Updated' >/dev/null
[[ ! -e note.txt ]] || { echo 'destroy left note.txt behind' >&2; exit 1; }
printf 'TypeScript provider passed on %s (data source + resource lifecycle)\n' "$ENGINE_NAME"
