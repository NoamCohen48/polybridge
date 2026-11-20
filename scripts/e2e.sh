#!/usr/bin/env bash
# End-to-end M0 check: drives the Python hello provider through a real engine.
#
#   scripts/e2e.sh [tofu|terraform]
#
# Uses binaries from .tools/bin if present, else from PATH.
set -euo pipefail

ENGINE_NAME="${1:-tofu}"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
ENGINE="$ROOT/.tools/bin/$ENGINE_NAME"
[[ -x "$ENGINE" ]] || ENGINE="$(command -v "$ENGINE_NAME")"
EXAMPLE="$ROOT/examples/hello-python"

pass=0
step() { printf '\n\033[1;34m== %s\033[0m\n' "$*"; }
ok()   { pass=$((pass + 1)); printf '\033[32m  ✓ %s\033[0m\n' "$*"; }
die()  { printf '\033[31m  ✗ %s\033[0m\n' "$*" >&2; exit 1; }

# ---------------------------------------------------------------- setup
step "build shim as terraform-provider-hello"
DEV="$ROOT/.build/dev"
mkdir -p "$DEV"
(cd "$ROOT" && go build -o "$DEV/terraform-provider-hello" ./cmd/terraform-provider-polybridge)
ok "built $DEV/terraform-provider-hello"

WORK="$ROOT/.build/e2e-$ENGINE_NAME"
rm -rf "$WORK"
mkdir -p "$WORK/files"
cp "$EXAMPLE/tf/main.tf" "$WORK/"
FILES="$WORK/files"

cat > "$WORK/cli.tfrc" <<EOF
provider_installation {
  dev_overrides {
    "polybridge/hello" = "$DEV"
  }
  direct {}
}
EOF
export TF_CLI_CONFIG_FILE="$WORK/cli.tfrc"
export POLYBRIDGE_MANIFEST="$EXAMPLE/polybridge.yaml"
export TF_IN_AUTOMATION=1

tf() { (cd "$WORK" && "$ENGINE" "$@" -no-color 2>&1); }
plan_code() { set +e; (cd "$WORK" && "$ENGINE" plan -detailed-exitcode -no-color -var "root=$FILES" "$@" > "$WORK/plan.txt" 2>&1); local c=$?; set -e; echo $c; }
out() { (cd "$WORK" && "$ENGINE" output -raw "$1"); }

echo "engine: $("$ENGINE" version | head -1)"

# ---------------------------------------------------------------- create
step "apply: create"
tf apply -auto-approve -var "root=$FILES" > "$WORK/apply1.txt" || { cat "$WORK/apply1.txt"; die "apply failed"; }
[[ "$(cat "$FILES/greeting.txt")" == "hello from python" ]] || die "file content wrong"
ok "file written by Python provider"
[[ "$(out read_back)" == "$(printf 'hello from python\n')" ]] || die "data source read_back mismatch: $(out read_back)"
ok "data source read it back"
[[ "$(out size)" == "18" ]] || die "size output: $(out size)"
ok "computed number attribute (size=18)"
ID1="$(out id)"; SHA1="$(out sha256)"

step "plan after apply is empty (no spurious diffs)"
[[ "$(plan_code)" == "0" ]] || { cat "$WORK/plan.txt"; die "expected no changes"; }
ok "no changes"

# ---------------------------------------------------------------- update
step "change content: update in place"
code=$(plan_code -var 'content=updated by terraform')
[[ "$code" == "2" ]] || { cat "$WORK/plan.txt"; die "expected changes"; }
grep -q "updated in-place" "$WORK/plan.txt" || { cat "$WORK/plan.txt"; die "expected in-place update"; }
grep -q "must be replaced" "$WORK/plan.txt" && die "content change should not replace"
ok "planned as in-place update"
tf apply -auto-approve -var "root=$FILES" -var 'content=updated by terraform' > "$WORK/apply2.txt" || { cat "$WORK/apply2.txt"; die "apply failed"; }
[[ "$(cat "$FILES/greeting.txt")" == "updated by terraform" ]] || die "file not updated"
[[ "$(out id)" == "$ID1" ]] || die "id changed on update (use_state_for_unknown broken)"
[[ "$(out sha256)" != "$SHA1" ]] || die "sha256 not recomputed"
ok "updated; id kept (use_state_for_unknown), sha256 recomputed"

# ---------------------------------------------------------------- drift
step "drift: file edited outside terraform"
echo "edited by hand" > "$FILES/greeting.txt"
code=$(plan_code -var 'content=updated by terraform')
[[ "$code" == "2" ]] || { cat "$WORK/plan.txt"; die "drift not detected"; }
ok "drift detected by ReadResource"
tf apply -auto-approve -var "root=$FILES" -var 'content=updated by terraform' > /dev/null
[[ "$(cat "$FILES/greeting.txt")" == "updated by terraform" ]] || die "drift not corrected"
ok "drift corrected"

step "drift: file deleted outside terraform"
rm "$FILES/greeting.txt"
code=$(plan_code -var 'content=updated by terraform')
grep -q "will be created" "$WORK/plan.txt" || { cat "$WORK/plan.txt"; die "missing file should be re-created"; }
ok "not_found -> planned re-create"
tf apply -auto-approve -var "root=$FILES" -var 'content=updated by terraform' > /dev/null
[[ -f "$FILES/greeting.txt" ]] || die "file not re-created"
ok "re-created"

# ---------------------------------------------------------------- replace
step "change path: requires_replace"
code=$(plan_code -var 'content=updated by terraform' -var 'file_name=renamed.txt')
grep -q "must be replaced" "$WORK/plan.txt" || { cat "$WORK/plan.txt"; die "expected replacement"; }
ok "planned as replacement"
tf apply -auto-approve -var "root=$FILES" -var 'content=updated by terraform' -var 'file_name=renamed.txt' > /dev/null
[[ ! -e "$FILES/greeting.txt" && -f "$FILES/renamed.txt" ]] || die "replace did not move the file"
[[ "$(out id)" == "$FILES/renamed.txt" ]] || die "id not updated after replace: $(out id)"
ok "old file deleted, new file created, id recomputed"

# ---------------------------------------------------------------- import
step "import"
tf state rm hello_file.greeting > /dev/null
tf import -var "root=$FILES" -var 'content=updated by terraform' -var 'file_name=renamed.txt' hello_file.greeting renamed.txt > "$WORK/import.txt" || { cat "$WORK/import.txt"; die "import failed"; }
ok "imported existing file"
tf apply -auto-approve -var "root=$FILES" -var 'content=updated by terraform' -var 'file_name=renamed.txt' > /dev/null
code=$(plan_code -var 'content=updated by terraform' -var 'file_name=renamed.txt')
[[ "$code" == "0" ]] || { cat "$WORK/plan.txt"; die "plan not empty after import + apply"; }
ok "converged after import"

# ---------------------------------------------------------------- errors
step "provider diagnostics reach the user"
echo "already here" > "$FILES/conflict.txt"
set +e
(cd "$WORK" && "$ENGINE" apply -auto-approve -no-color -var "root=$FILES" -var 'file_name=conflict.txt' > "$WORK/conflict.txt" 2>&1)
code=$?
set -e
[[ $code -ne 0 ]] && grep -q "File already exists" "$WORK/conflict.txt" || { cat "$WORK/conflict.txt"; die "expected the provider's error diagnostic"; }
ok "error diagnostic shown: File already exists"
rm -f "$FILES/conflict.txt"
tf apply -auto-approve -var "root=$FILES" -var 'content=updated by terraform' -var 'file_name=renamed.txt' > /dev/null

# ---------------------------------------------------------------- destroy
step "destroy"
tf destroy -auto-approve -var "root=$FILES" -var 'content=updated by terraform' -var 'file_name=renamed.txt' > /dev/null
[[ -z "$(ls -A "$FILES")" ]] || die "files left after destroy: $(ls "$FILES")"
ok "all files removed"

# ---------------------------------------------------------------- orphans
step "no orphaned provider processes"
sleep 1
if pgrep -f "$EXAMPLE/.venv/bin/python.*provider.py|python3? provider.py" > /dev/null; then
  pgrep -af "provider.py"
  die "provider.py processes left behind"
fi
ok "none left"

printf '\n\033[1;32mM0 e2e passed on %s: %d checks\033[0m\n' "$("$ENGINE" version | head -1)" "$pass"
