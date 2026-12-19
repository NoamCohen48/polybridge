#!/usr/bin/env bash
# End-to-end M0 check: drives the Python hello provider through a real engine.
#
#   scripts/e2e.sh [tofu|terraform] [example] [local|docker]
#
# example: a directory under examples/ (default hello-python). All examples
# implement the same hello provider and run the same scenario
# (examples/hello-python/tf/main.tf).
# docker: build the example's Dockerfile and run it with the docker adapter
# instead of the example's own polybridge.yaml.
#
# Uses binaries from .tools/bin if present, else from PATH.
set -euo pipefail

ENGINE_NAME="${1:-tofu}"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
ENGINE="$ROOT/.tools/bin/$ENGINE_NAME"
[[ -x "$ENGINE" ]] || ENGINE="$(command -v "$ENGINE_NAME")"
EXAMPLE_NAME="${2:-hello-python}"
EXAMPLE="$ROOT/examples/$EXAMPLE_NAME"
[[ -f "$EXAMPLE/polybridge.yaml" ]] || { echo "no such example: $EXAMPLE" >&2; exit 1; }
RUNTIME="${3:-local}"
SUFFIX=""; [[ "$RUNTIME" == "local" ]] || SUFFIX="-$RUNTIME"

pass=0
step() { printf '\n\033[1;34m== %s\033[0m\n' "$*"; }
ok()   { pass=$((pass + 1)); printf '\033[32m  ✓ %s\033[0m\n' "$*"; }
die()  { printf '\033[31m  ✗ %s\033[0m\n' "$*" >&2; exit 1; }

# ---------------------------------------------------------------- setup
step "build polybridge"
DEV="$ROOT/.build/dev"
mkdir -p "$DEV"
(cd "$ROOT" && go build -o "$DEV/polybridge" ./cmd/polybridge)
PB="$DEV/polybridge"
TARGET="$(go env GOOS)_$(go env GOARCH)"
ok "built $PB"

WORK="$ROOT/.build/e2e-$ENGINE_NAME-$EXAMPLE_NAME$SUFFIX"
rm -rf "$WORK"
mkdir -p "$WORK/files"
cp "$ROOT/examples/hello-python/tf/main.tf" "$WORK/"
FILES="$WORK/files"

# Sandbox: Terraform, OpenTofu and polybridge all get a home directory inside
# the work dir, so the real ~/.terraform.d, ~/.terraformrc and XDG dirs are
# never read or written. uv keeps using its real cache and Pythons.
UV_CACHE_DIR="$(uv cache dir)"; UV_PYTHON_INSTALL_DIR="$(uv python dir)"
GOCACHE="$(go env GOCACHE)"; GOMODCACHE="$(go env GOMODCACHE)"; GOPATH="$(go env GOPATH)"
export UV_CACHE_DIR UV_PYTHON_INSTALL_DIR GOCACHE GOMODCACHE GOPATH
export PATH="$DEV:$(dirname "$ENGINE"):$PATH"  # the launcher add installs runs `polybridge` from PATH
export HOME="$WORK/home" XDG_DATA_HOME="$WORK/home/.local/share" XDG_CONFIG_HOME="$WORK/home/.config" XDG_CACHE_HOME="$WORK/home/.cache"
export CHECKPOINT_DISABLE=1
unset TF_CLI_CONFIG_FILE TF_PLUGIN_CACHE_DIR POLYBRIDGE_MANIFEST POLYBRIDGE_PLUGIN_DIR
mkdir -p "$HOME"
PLUGINS="$HOME/.terraform.d/plugins/polybridge.local/polybridge/hello"
export TF_IN_AUTOMATION=1

tf() { (cd "$WORK" && "$ENGINE" "$@" -no-color 2>&1); }
plan_code() { set +e; (cd "$WORK" && "$ENGINE" plan -detailed-exitcode -no-color -var "root=$FILES" "$@" > "$WORK/plan.txt" 2>&1); local c=$?; set -e; echo $c; }
out() { (cd "$WORK" && "$ENGINE" output -raw "$1"); }

echo "engine: $("$ENGINE" version | head -1)"

# The manifest every install below uses.
MANIFEST="$EXAMPLE/polybridge.yaml"
IMAGE="polybridge-$EXAMPLE_NAME:e2e"
if [[ "$RUNTIME" == "docker" ]]; then
  step "docker: build the provider image"
  [[ -f "$EXAMPLE/Dockerfile" ]] || die "$EXAMPLE_NAME has no Dockerfile"
  docker build -q -f "$EXAMPLE/Dockerfile" -t "$IMAGE" "$ROOT" > /dev/null 2>"$WORK/docker-build.txt" || { cat "$WORK/docker-build.txt"; die "docker build failed"; }
  ok "built $IMAGE"
  # The provider writes files under $FILES, a host path: mount it at the same path.
  MANIFEST="$WORK/polybridge.yaml"
  printf '%s\n' 'provider: { name: hello, version: 0.1.0 }' 'runtime:' '  adapter: docker' '  params:' \
    "    image: $IMAGE" "    mount: [\"$FILES:$FILES\"]" '    pass-env: [HELLO_TEST_READ_DELAY]' > "$MANIFEST"
fi

# ---------------------------------------------------------------- install
step "install: polybridge init from the project's provider list"
printf 'providers:\n  hello:\n    from: %s\n' "$MANIFEST" > "$WORK/polybridge.providers.yaml"
(cd "$WORK" && "$PB" init --engine "$ENGINE_NAME" -- -no-color > "$WORK/init.txt" 2>&1) || { cat "$WORK/init.txt"; die "polybridge init failed"; }
grep -q 'ok (hello 0.1.0: 1 resource, 1 data source)' "$WORK/init.txt" || { cat "$WORK/init.txt"; die "init did not check the provider"; }
INST="$PLUGINS/0.1.0/$TARGET"
STORE="$XDG_CONFIG_HOME/polybridge/providers/polybridge.local/polybridge/hello/0.1.0.yaml"
[[ -x "$INST/terraform-provider-hello_v0.1.0" && -f "$STORE" ]] || die "nothing installed at $INST / $STORE"
grep -q 'exec "${POLYBRIDGE_BIN:-polybridge}" shim "$0"' "$INST/terraform-provider-hello_v0.1.0" || die "plugin is not the launcher"
[[ "$(ls -A "$INST")" == "terraform-provider-hello_v0.1.0" ]] || die "the plugin dir (hashed by the lock file) holds more than the shim: $(ls -A "$INST")"
ok "started the provider to check it; launcher in $INST, command in $STORE"
"$PB" list | grep -q "polybridge.local/polybridge/hello  0.1.0" || { "$PB" list; die "polybridge list"; }
ok "polybridge list shows it"
grep -q "Installing polybridge.local/polybridge/hello v0.1.0" "$WORK/init.txt" || { cat "$WORK/init.txt"; die "init did not use the local plugin directory"; }
ok "init found it in ~/.terraform.d/plugins, no CLI configuration"
"$PB" add hello --env PB_E2E_REINSTALL=1 --from "$MANIFEST" > /dev/null
"$PB" list | grep -q "polybridge.local/polybridge/hello  0.1.0" || die "list after re-add"
[[ "$(plan_code)" == "2" ]] || { cat "$WORK/plan.txt"; die "plan failed after changing the command (lock file hash?)"; }
ok "changing the command needs no init: the lock file's hash covers only the launcher"
(cd "$ROOT" && go build -ldflags "-X main.version=e2e-rebuilt" -o "$PB" ./cmd/polybridge)
[[ "$(plan_code)" == "2" ]] || { cat "$WORK/plan.txt"; die "plan failed after rebuilding polybridge"; }
(cd "$ROOT" && go build -o "$PB" ./cmd/polybridge)
ok "a different polybridge binary needs no init either"

step "install: the provider's version is checked"
set +e; "$PB" add hello --version 0.3.0 --from "$MANIFEST" > "$WORK/add-bad.txt" 2>&1; code=$?; set -e
[[ $code -ne 0 ]] && grep -q "Terraform is using hello 0.3.0, but .* started hello 0.1.0" "$WORK/add-bad.txt" || { cat "$WORK/add-bad.txt"; die "add accepted the wrong version"; }
[[ ! -e "$PLUGINS/0.3.0" ]] || die "a failed add installed something"
ok "add refuses a version the code doesn't report"
"$PB" add hello --version 0.2.0 --no-check --from "$MANIFEST" > /dev/null
MIS="$WORK/mismatch"
mkdir -p "$MIS"
printf '%s\n' 'terraform {' '  required_providers {' \
  '    hello = { source = "polybridge.local/polybridge/hello", version = "0.2.0" }' '  }' '}' 'provider "hello" {}' > "$MIS/main.tf"
(cd "$MIS" && "$ENGINE" init -no-color > init.txt 2>&1) || { cat "$MIS/init.txt"; die "init of 0.2.0 failed"; }
set +e; (cd "$MIS" && "$ENGINE" plan -no-color > plan.txt 2>&1); code=$?; set -e
[[ $code -ne 0 ]] && grep -q "version mismatch: Terraform is using hello 0.2.0" "$MIS/plan.txt" || { cat "$MIS/plan.txt"; die "plan ran code of another version"; }
ok "plan fails when the command runs another version than Terraform installed"
"$PB" remove hello --version 0.2.0 > /dev/null
[[ ! -e "$PLUGINS/0.2.0" && -e "$PLUGINS/0.1.0" ]] || die "remove --version removed the wrong thing"
ok "polybridge remove --version"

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

# ---------------------------------------------------------------- nested attributes
step "nested: computed values inside nested objects"
[[ "$(out extra_ids)" == "$FILES/notes.txt" ]] || die "extra_files[0].id: $(out extra_ids)"
[[ "$(cat "$FILES/notes.txt")" == "first note" ]] || die "companion file not written"
[[ -n "$(out written_at)" ]] || die "metadata.written_at empty"
ok "extra_files[0].id and metadata.written_at filled in by the provider"
XID="$(out extra_ids)"; XSHA="$(out extra_shas)"; WAT="$(out written_at)"

step "nested: change extra_files[0].content -> update in place, id kept"
X2='extras=[{name="notes.txt",content="second note"}]'
code=$(plan_code -var "$X2")
grep -q "updated in-place" "$WORK/plan.txt" && ! grep -q "must be replaced" "$WORK/plan.txt" || { cat "$WORK/plan.txt"; die "expected in-place update"; }
ok "planned in place"
tf apply -auto-approve -var "root=$FILES" -var "$X2" > /dev/null
[[ "$(out extra_ids)" == "$XID" ]] || die "nested id changed (nested use_state_for_unknown broken)"
[[ "$(out extra_shas)" != "$XSHA" ]] || die "nested sha256 not recomputed"
[[ "$(out written_at)" != "$WAT" ]] || die "metadata.written_at not recomputed"
[[ "$(cat "$FILES/notes.txt")" == "second note" ]] || die "companion file not updated"
ok "nested id kept; nested sha256 and metadata.written_at recomputed"

step "nested: add a list element -> update in place, not replacement"
X3='extras=[{name="notes.txt",content="second note"},{name="todo.txt",content="ship M1"}]'
code=$(plan_code -var "$X3")
grep -q "updated in-place" "$WORK/plan.txt" && ! grep -q "must be replaced" "$WORK/plan.txt" || { cat "$WORK/plan.txt"; die "adding an element must not replace"; }
ok "new element with requires_replace field does not force replacement"
tf apply -auto-approve -var "root=$FILES" -var "$X3" > /dev/null
[[ "$(cat "$FILES/todo.txt")" == "ship M1" ]] || die "second companion not written"
ok "second companion file written"

step "nested: rename extra_files[0].name -> requires_replace at depth"
X4='extras=[{name="renamed-notes.txt",content="second note"},{name="todo.txt",content="ship M1"}]'
code=$(plan_code -var "$X4")
grep -q "must be replaced" "$WORK/plan.txt" || { cat "$WORK/plan.txt"; die "nested requires_replace did not force replacement"; }
grep -q "forces replacement" "$WORK/plan.txt" || { cat "$WORK/plan.txt"; die "plan should mark the nested attribute"; }
ok "planned as replacement, nested attribute marked"
tf apply -auto-approve -var "root=$FILES" -var "$X4" > /dev/null
[[ ! -e "$FILES/notes.txt" && -f "$FILES/renamed-notes.txt" ]] || die "rename did not replace the companion file"
ok "replaced"

step "nested: change a set element -> update in place"
A2='acl=[{user="alice",access="rw"},{user="bob",access="rw"}]'
code=$(plan_code -var "$X4" -var "$A2")
grep -q "updated in-place" "$WORK/plan.txt" && ! grep -q "must be replaced" "$WORK/plan.txt" || { cat "$WORK/plan.txt"; die "set change should update in place"; }
tf apply -auto-approve -var "root=$FILES" -var "$X4" -var "$A2" > /dev/null
ok "set-nested change applied in place"

step "nested: no spurious diffs"
[[ "$(plan_code -var "$X4" -var "$A2")" == "0" ]] || { cat "$WORK/plan.txt"; die "expected no changes"; }
ok "no changes after nested updates"

step "nested: companion file deleted outside terraform -> drift"
rm "$FILES/todo.txt"
[[ "$(plan_code -var "$X4" -var "$A2")" == "2" ]] || { cat "$WORK/plan.txt"; die "nested drift not detected"; }
ok "drift in a nested element detected"

step "restore defaults"
tf apply -auto-approve -var "root=$FILES" > /dev/null
[[ "$(plan_code)" == "0" ]] || { cat "$WORK/plan.txt"; die "not converged on defaults"; }
[[ ! -e "$FILES/todo.txt" && ! -e "$FILES/renamed-notes.txt" && -f "$FILES/notes.txt" ]] || die "removed companions not cleaned up: $(ls "$FILES")"
ok "back to defaults; removed companion files deleted"

# ---------------------------------------------------------------- defaults
step "defaults: resource attribute default shown in the plan and state"
[[ "$(out encoding)" == "utf-8" ]] || die "encoding default not in state: $(out encoding)"
ok "encoding = utf-8 without being configured"
code=$(plan_code -var 'encoding=utf-16')
grep -q '"utf-8" -> "utf-16"' "$WORK/plan.txt" && grep -q "updated in-place" "$WORK/plan.txt" || { cat "$WORK/plan.txt"; die "expected utf-8 -> utf-16 in place"; }
tf apply -auto-approve -var "root=$FILES" -var 'encoding=utf-16' > /dev/null
[[ "$(out size)" == "38" && "$(out read_back)" == "$(printf 'hello from python\n')" ]] || die "utf-16 not applied: size $(out size)"
ok "set explicitly: file rewritten as UTF-16 (38 bytes), read back through the data source"
code=$(plan_code)
grep -q '"utf-16" -> "utf-8"' "$WORK/plan.txt" || { cat "$WORK/plan.txt"; die "removing the setting should plan the default back"; }
tf apply -auto-approve -var "root=$FILES" > /dev/null
[[ "$(out size)" == "18" && "$(plan_code)" == "0" ]] || die "not back on the default"
ok "unset again: plan goes back to the default"

# ---------------------------------------------------------------- update
step "change content: update in place"
code=$(plan_code -var 'content=updated by terraform')
[[ "$code" == "2" ]] || { cat "$WORK/plan.txt"; die "expected changes"; }
grep -q "updated in-place" "$WORK/plan.txt" || { cat "$WORK/plan.txt"; die "expected in-place update"; }
grep -q "must be replaced" "$WORK/plan.txt" && die "content change should not replace"
ok "planned as in-place update"
NEWSHA="$(printf 'updated by terraform' | sha256sum | cut -d' ' -f1)"
grep -q "\"$SHA1\" -> \"$NEWSHA\"" "$WORK/plan.txt" && grep -Eq 'size += 18 -> 20' "$WORK/plan.txt" \
  || { cat "$WORK/plan.txt"; die "custom plan should show the new sha256 and size"; }
grep -Eq '~ (sha256|size) += .*known after apply' "$WORK/plan.txt" && { cat "$WORK/plan.txt"; die "sha256/size should be known at plan time"; }
ok "custom plan: new sha256 and size shown in the plan, not (known after apply)"
tf apply -auto-approve -var "root=$FILES" -var 'content=updated by terraform' > "$WORK/apply2.txt" || { cat "$WORK/apply2.txt"; die "apply failed"; }
[[ "$(cat "$FILES/greeting.txt")" == "updated by terraform" ]] || die "file not updated"
[[ "$(out id)" == "$ID1" ]] || die "id changed on update (use_state_for_unknown broken)"
[[ "$(out sha256)" != "$SHA1" ]] || die "sha256 not recomputed"
ok "updated; id kept (use_state_for_unknown), sha256 recomputed"
[[ "$(out sha256)" == "$NEWSHA" ]] || die "applied sha256 differs from the planned one"

step "custom plan: provider decides replacement from the values"
code=$(plan_code -var 'content=updated by terraform' -var 'owner=other-team')
grep -q "must be replaced" "$WORK/plan.txt" && grep -q "forces replacement" "$WORK/plan.txt" \
  || { cat "$WORK/plan.txt"; die "changing metadata.owner should force replacement"; }
ok "metadata.owner change planned as replacement"

# ---------------------------------------------------------------- drift
step "drift: file edited outside terraform"
echo "edited by hand" > "$FILES/greeting.txt"
code=$(plan_code -var 'content=updated by terraform')
[[ "$code" == "2" ]] || { cat "$WORK/plan.txt"; die "drift not detected"; }
ok "drift detected by ReadResource"
grep -q "File changed outside Terraform" "$WORK/plan.txt" || { cat "$WORK/plan.txt"; die "expected the private-state drift warning"; }
ok "private state: provider compared the file with the hash it stored at write time"
tf apply -auto-approve -var "root=$FILES" -var 'content=updated by terraform' > /dev/null
[[ "$(cat "$FILES/greeting.txt")" == "updated by terraform" ]] || die "drift not corrected"
plan_code -var 'content=updated by terraform' > /dev/null
grep -q "File changed outside Terraform" "$WORK/plan.txt" && { cat "$WORK/plan.txt"; die "warning should stop after apply"; }
# State stores private data base64-encoded, and the framework base64-encodes each key's value inside it.
python3 -c 'import base64 as b,json,sys; r=[r for r in json.load(open(sys.argv[1]))["resources"] if r["mode"]=="managed"][0]
print(b.b64decode(json.loads(b.b64decode(r["instances"][0]["private"]))["polybridge"]).decode())' "$WORK/terraform.tfstate" \
  | grep -q '"written_sha256"' || die "private state not stored in the state file"
ok "drift corrected; no warning once rewritten; private data stored in state"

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

# ---------------------------------------------------------------- validation
# Every plan below must fail at plan time with the given message. The current
# resource vars are content/file_name as set by the steps above.
CUR=(-var 'content=updated by terraform' -var 'file_name=renamed.txt')
plan_fails() {
  local want="$1"; shift
  local code; code=$(plan_code "${CUR[@]}" "$@")
  # Engines wrap long messages, so match against whitespace-normalised output.
  [[ "$code" == "1" ]] && tr -s ' \n' '  ' < "$WORK/plan.txt" | grep -qF -- "$want" || { cat "$WORK/plan.txt"; die "expected the plan to fail with: $want"; }
}

step "validation: declarative validators, checked by the shim"
plan_fails 'Attribute acl.access must be one of: "r", "rw", got: "admin"' -var 'acl=[{user="eve",access="admin"}]'
ok "one_of inside a set-nested attribute (acl.access)"
plan_fails 'must be an octal file mode such as "0644", got: "999"' -var 'mode=999'
ok "pattern with a custom message (mode)"
plan_fails 'must contain at most 5 elements, got: 6' \
  -var "extras=[$(for i in 1 2 3 4 5 6; do printf '{name="x%s.txt",content=""},' $i; done)]"
ok "size on a list-nested attribute (extra_files)"
plan_fails 'Attribute tags["env"] must not contain whitespace, got: "has space"' -var 'tags={env="has space",owner="ok"}'
ok "element validator on each map value, naming the key (tags[\"env\"])"

step "validation: config rule across attributes"
plan_fails 'Only one of mode, executable may be set' -var 'mode=0600' -var 'executable=true'
ok "conflicting(mode, executable)"

step "validation: custom validate() in the provider"
plan_fails 'Duplicate file name' -var 'extras=[{name="a.txt",content=""},{name="a.txt",content=""}]'
ok "error from ValidateResourceConfig at plan time"

step "validation: valid values apply"
tf apply -auto-approve -var "root=$FILES" "${CUR[@]}" -var 'mode=0600' > "$WORK/apply-mode.txt" || { cat "$WORK/apply-mode.txt"; die "apply with mode failed"; }
[[ "$(stat -c %a "$FILES/renamed.txt")" == "600" ]] || die "mode not applied: $(stat -c %a "$FILES/renamed.txt")"
[[ "$(plan_code "${CUR[@]}" -var 'mode=0600')" == "0" ]] || { cat "$WORK/plan.txt"; die "expected no changes"; }
ok "mode=0600 applied, no diff afterwards"

step "defaults: provider configuration default (mkdirs = true)"
tf apply -auto-approve -var "root=$FILES" "${CUR[@]}" -var 'file_name=sub/dir/deep.txt' > "$WORK/apply-deep.txt" || { cat "$WORK/apply-deep.txt"; die "apply into a new directory failed"; }
[[ -f "$FILES/sub/dir/deep.txt" ]] || die "file not created in a new directory"
ok "unset mkdirs reached the provider as true"
set +e
(cd "$WORK" && "$ENGINE" apply -auto-approve -no-color -var "root=$FILES" "${CUR[@]}" -var 'file_name=other/x.txt' -var 'mkdirs=false' > "$WORK/apply-nodir.txt" 2>&1)
code=$?
set -e
[[ $code -ne 0 ]] && grep -q "Directory does not exist" "$WORK/apply-nodir.txt" || { cat "$WORK/apply-nodir.txt"; die "mkdirs=false should refuse a missing directory"; }
ok "mkdirs = false honoured"
CUR+=(-var 'file_name=sub/dir/deep.txt')

# ---------------------------------------------------------------- timeouts
step "timeouts: the user's timeouts block bounds the provider call"
plan_fails 'must be a positive duration such as "90s", "30m" or "1h30m", got: "soon"' -var 'read_timeout=soon'
ok "invalid duration rejected at plan time"
tf apply -auto-approve -var "root=$FILES" "${CUR[@]}" -var 'read_timeout=1s' > "$WORK/apply-timeout.txt" || { cat "$WORK/apply-timeout.txt"; die "apply with read_timeout failed"; }
[[ "$(plan_code "${CUR[@]}" -var 'read_timeout=1s')" == "0" ]] || { cat "$WORK/plan.txt"; die "timeouts block caused a diff"; }
ok "timeouts block stored in state, no diff"
# Compare with a normal plan: starting the provider costs more in a container.
ms() { echo $(( $(date +%s%N) / 1000000 )); }
start=$(ms); plan_code "${CUR[@]}" -var 'read_timeout=1s' > /dev/null; base=$(( $(ms) - start ))
export HELLO_TEST_READ_DELAY=6
start=$(ms)
plan_fails 'within 1s (timeouts.read)' -var 'read_timeout=1s'
took=$(( $(ms) - start ))
(( took < base + 4000 )) || die "plan took ${took}ms (${base}ms without the delay); the 1s read deadline was not enforced"
unset HELLO_TEST_READ_DELAY
ok "slow ReadResource cut off after 1s, error names timeouts.read"
tf apply -auto-approve -var "root=$FILES" "${CUR[@]}" > /dev/null
[[ "$(plan_code "${CUR[@]}")" == "0" ]] || { cat "$WORK/plan.txt"; die "not converged after removing the timeout"; }
ok "back to the provider's default timeout"

# ---------------------------------------------------------------- destroy
step "destroy"
tf destroy -auto-approve -var "root=$FILES" "${CUR[@]}" > /dev/null
rm -r "$FILES/sub"  # directories made by mkdirs are not owned by the resource
[[ -z "$(ls -A "$FILES")" ]] || die "files left after destroy: $(ls "$FILES")"
ok "all files removed"

# ---------------------------------------------------------------- orphans
step "no orphaned provider processes"
sleep 1
if [[ "$RUNTIME" == "docker" ]]; then
  left="$(docker ps -a --filter label=polybridge.owner --filter "ancestor=$IMAGE" --format '{{.Names}} {{.Status}}')"
  [[ -z "$left" ]] || { echo "$left"; die "containers left behind"; }
  ok "no containers left"
elif pgrep -f "$EXAMPLE/.venv/bin/python.*provider.py|python3? provider.py|$EXAMPLE/.venv/bin/hello-provider" > /dev/null; then
  pgrep -af "provider[.]py|hello-provider"
  die "provider processes left behind"
else
  ok "none left"
fi

printf '\n\033[1;32me2e passed: %s on %s, %d checks\033[0m\n' "$EXAMPLE_NAME" "$("$ENGINE" version | head -1)" "$pass"
