#!/usr/bin/env bash
# Verify real saved state can cross a resource schema change.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
ENGINE_NAME="${1:-tofu}"
ENGINE="$ROOT/.tools/bin/$ENGINE_NAME"
[[ -x "$ENGINE" ]] || ENGINE="$(command -v "$ENGINE_NAME")"
SDK="$ROOT/sdk/python"
DEV="$ROOT/.build/dev"
mkdir -p "$DEV"
(cd "$ROOT" && go build -o "$DEV/polybridge" ./cmd/polybridge)
WORK="$(mktemp -d "$ROOT/.build/upgrade-$ENGINE_NAME.XXXXXX")"
UV_CACHE_DIR="$(uv cache dir)"
UV_PYTHON_INSTALL_DIR="$(uv python dir)"
export UV_CACHE_DIR UV_PYTHON_INSTALL_DIR
export PATH="$DEV:$(dirname "$ENGINE"):$PATH"
export HOME="$WORK/home" XDG_DATA_HOME="$WORK/home/.local/share" XDG_CONFIG_HOME="$WORK/home/.config" XDG_CACHE_HOME="$WORK/home/.cache"
export CHECKPOINT_DISABLE=1 TF_IN_AUTOMATION=1
unset TF_CLI_CONFIG_FILE TF_PLUGIN_CACHE_DIR TF_DATA_DIR POLYBRIDGE_MANIFEST POLYBRIDGE_PLUGIN_DIR POLYBRIDGE_CONFIG_DIR POLYBRIDGE_BIN
mkdir -p "$HOME"
cd "$WORK"

cat > provider.py <<'PY'
import os
import sys

from polybridge import Provider, ProviderError, Resource, Timeouts, attr

app = Provider("migration", version=sys.argv[1])


class Record(Resource):
    name: str

    def delete(self, ctx):
        pass


if app.version == "0.1.0":
    @app.resource("record")
    class OldRecord(Record):
        __timeouts__ = Timeouts(read="30s", update="30s")
        legacy_length: str = attr(computed=True)

        def create(self, ctx):
            self.legacy_length = "length:7"
            ctx.private["token"] = "original"


else:
    def upgrade_v0(state):
        assert "timeouts" not in state
        state["length"] = int(state.pop("legacy_length").removeprefix("length:"))
        if os.environ.get("UPGRADE_TEST_INVALID"):
            del state["name"]
        return state


    @app.resource("record", schema_version=2, state_upgraders={0: upgrade_v0})
    class NewRecord(Record):
        __timeouts__ = Timeouts(read="30s", delete="30s")
        length: int = attr(computed=True)

        def read(self, ctx):
            if self.length != 7 or ctx.private.get("token") != "original":
                raise ProviderError("Migration lost resource data")


app.serve()
PY

config() {
  cat > main.tf <<EOF_CONFIG
terraform {
  required_providers {
    migration = {
      source  = "polybridge.local/polybridge/migration"
      version = "$1"
    }
  }
}

resource "migration_record" "example" {
  name = "keep"
  timeouts {
    read = "45s"
  }
}
EOF_CONFIG
}

install() {
  polybridge add migration exec -- uv run --frozen --project "$SDK" python "$WORK/provider.py" "$1"
}

tf() { "$ENGINE" "$@" -no-color; }

install 0.1.0
config 0.1.0
tf init -input=false
tf apply -input=false -auto-approve
cp terraform.tfstate prior.tfstate

install 0.2.0
config 0.2.0
tf init -input=false -upgrade
if UPGRADE_TEST_INVALID=1 tf apply -input=false -auto-approve -refresh-only > invalid.log 2>&1; then
  echo "Upgrade unexpectedly accepted missing state" >&2
  exit 1
fi
grep -q 'missing attribute' invalid.log || { cat invalid.log; exit 1; }
cmp prior.tfstate terraform.tfstate

tf apply -input=false -auto-approve -refresh-only
python3 - <<'PY'
import json

with open("terraform.tfstate") as f:
    instance = json.load(f)["resources"][0]["instances"][0]
assert instance["schema_version"] == 2, instance
assert instance["attributes"] == {
    "length": 7,
    "name": "keep",
    "timeouts": {"delete": None, "read": "45s"},
}, instance
PY
tf plan -input=false -detailed-exitcode
echo "State upgrade passed on $ENGINE_NAME (0 -> 2; no replacement)"
