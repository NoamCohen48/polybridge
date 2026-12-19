#!/usr/bin/env bash
# Orphan check: SIGKILL the shim while OpenTofu holds it open, and verify the
# provider child process tree dies with it (with docker: that its container is
# removed). Run scripts/e2e.sh with the same arguments first (it builds the shim
# and the work dir).
#
#   scripts/chaos.sh [tofu|terraform] [example] [local|docker]
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
ENGINE_NAME="${1:-tofu}"
EXAMPLE_NAME="${2:-hello-python}"
ENGINE="$ROOT/.tools/bin/$ENGINE_NAME"
[[ -x "$ENGINE" ]] || ENGINE="$(command -v "$ENGINE_NAME")"
RUNTIME="${3:-local}"
SUFFIX=""; [[ "$RUNTIME" == "local" ]] || SUFFIX="-$RUNTIME"
WORK="$ROOT/.build/e2e-$ENGINE_NAME-$EXAMPLE_NAME$SUFFIX"
SHIM_BIN="$ROOT/.build/dev/polybridge"  # what the installed launcher execs
[[ -d "$WORK" && -x "$SHIM_BIN" ]] || { echo "run scripts/e2e.sh $ENGINE_NAME $EXAMPLE_NAME $RUNTIME first" >&2; exit 1; }

# The sandbox e2e.sh installed the provider into (see there).
UV_CACHE_DIR="$(uv cache dir)"; UV_PYTHON_INSTALL_DIR="$(uv python dir)"
export UV_CACHE_DIR UV_PYTHON_INSTALL_DIR
export PATH="$ROOT/.build/dev:$PATH"
export HOME="$WORK/home" XDG_DATA_HOME="$WORK/home/.local/share" XDG_CONFIG_HOME="$WORK/home/.config" XDG_CACHE_HOME="$WORK/home/.cache"
export CHECKPOINT_DISABLE=1
unset TF_CLI_CONFIG_FILE TF_PLUGIN_CACHE_DIR POLYBRIDGE_MANIFEST POLYBRIDGE_PLUGIN_DIR

# Processes whose executable is the shim binary.
find_shim() {
  for p in /proc/[0-9]*; do
    [[ "$(readlink "$p/exe" 2>/dev/null)" == "$SHIM_BIN" ]] && { basename "$p"; return; }
  done
  return 0
}

# Create a resource, then run a plan whose refresh (ReadResource) sleeps, so
# the shim and its child are alive long enough to be killed mid-operation.
(cd "$WORK" && "$ENGINE" apply -auto-approve -no-color -var "root=$WORK/files" > /dev/null)
trap '(cd "$WORK" && "$ENGINE" destroy -auto-approve -no-color -var "root=$WORK/files" > /dev/null 2>&1)' EXIT
# The engine itself in the background (no subshell), so it can be killed and
# waited for: a plan left running holds the state lock and the destroy in the
# trap fails.
HELLO_TEST_READ_DELAY=30 "$ENGINE" -chdir="$WORK" plan -no-color -var "root=$WORK/files" > /dev/null 2>&1 &
CONSOLE=$!
stop_console() { kill -9 "$CONSOLE" 2>/dev/null || true; wait "$CONSOLE" 2>/dev/null || true; }

SHIM=""; CHILD=""
if [[ "$RUNTIME" == "docker" ]]; then
  running() { docker ps -a --filter "label=polybridge.owner=$SHIM" --format '{{.Names}} {{.Status}}'; }
  for _ in $(seq 1 120); do
    SHIM="$(find_shim)"
    [[ -n "$SHIM" && -n "$(running)" ]] && break
    sleep 0.25
  done
  [[ -n "$SHIM" && -n "$(running)" ]] || { echo "shim/container never started" >&2; stop_console; exit 1; }
  echo "shim pid $SHIM, container: $(running)"
  kill -9 "$SHIM"
  # The docker CLI dies with the shim (Pdeathsig); the provider sees its stdin
  # close and exits, and --rm removes the container. No later shim start (whose
  # sweep would also remove it) is needed.
  for _ in $(seq 1 40); do
    [[ -z "$(running)" ]] && break
    sleep 0.25
  done
  stop_console
  if [[ -n "$(running)" ]]; then
    echo "ORPHANED: container left: $(running)" >&2
    exit 1
  fi
  echo "OK: the container was removed after SIGKILL of the shim"
  exit 0
fi

for _ in $(seq 1 80); do
  SHIM="$(find_shim)"
  if [[ -n "$SHIM" ]]; then
    CHILD="$(pgrep -P "$SHIM" | head -1 || true)"   # uv (its own process group)
    [[ -n "$CHILD" ]] && pgrep -g "$CHILD" -f '(provider[.]py|hello-provider)' > /dev/null && break
  fi
  sleep 0.25
done
[[ -n "$SHIM" && -n "$CHILD" ]] || { echo "shim/child never started" >&2; stop_console; exit 1; }

group() { pgrep -g "$CHILD" | paste -sd, -; }
echo "shim pid $SHIM, child process group $CHILD:"
ps -o pid,ppid,pgid,args -p "$(group)" | sed 's/^/  /'

kill -9 "$SHIM"
for _ in $(seq 1 20); do
  pgrep -g "$CHILD" > /dev/null || break
  sleep 0.25
done

stop_console

if pgrep -g "$CHILD" > /dev/null; then
  echo "ORPHANED: processes left in group $CHILD:" >&2
  ps -o pid,args -p "$(group)" >&2
  exit 1
fi
echo "OK: whole child process group exited after SIGKILL of the shim"
