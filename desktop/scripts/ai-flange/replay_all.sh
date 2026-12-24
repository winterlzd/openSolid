#!/bin/bash
# Rebuild the demonstration in a fresh directory through stdio MCP.
set -euo pipefail
scripts="$(cd "$(dirname "$0")" && pwd)"
app="$scripts/../../build/darwin-arm64/openSolid.app/Contents/MacOS/openSolid"
if [[ ! -x "$app" ]]; then app=/Applications/openSolid.app/Contents/MacOS/openSolid; fi
export OPEN_SOLID_EXE="${OPEN_SOLID_EXE:-$app}"
if [[ ! -x "$OPEN_SOLID_EXE" ]]; then
    echo 'Set OPEN_SOLID_EXE to the openSolid executable.' >&2
    exit 1
fi
if [[ "$OPEN_SOLID_EXE" != /* ]]; then export OPEN_SOLID_EXE="$PWD/$OPEN_SOLID_EXE"; fi
if [[ $# -gt 0 ]]; then
    mkdir "$1"
    cd "$1"
else
    cd "$(mktemp -d "${TMPDIR:-$PWD}/openSolid-flange.XXXXXXXX")"
fi
echo "Output directory $PWD"
unset PYTHONOPTIMIZE
for stage in stage1_parts stage2_assembly stage3_drawing stage4_verify stage5_acceptance; do
    python3 -B "$scripts/$stage.py"
done

python3 - <<'PY'
import json, pathlib
base = pathlib.Path.cwd()
v = json.loads((base / "verification.json").read_text(encoding="utf-8"))
print("\n=== REPLAY VERIFIED ===")
print("parts:", {k: round(x["volume"], 6) for k, x in v["parts"].items()})
print("assembly:", v["assembly"]["solverStatus"], "instances", v["assembly"]["totalInstances"],
      "interference", v["assembly"]["interference"]["interferenceCount"],
      "contacts", v["assembly"]["interference"]["contactCount"],
      "volume", round(v["assembly"]["mass"]["volume"], 6), "mass", round(v["assembly"]["mass"]["mass"], 6))
print("drawing:", v["drawing"]["linkedCount"], "linked /", v["drawing"]["localCount"], "local; validate ok =", v["drawing"]["validate"]["ok"])
print("strict drawing",v["drawing"]["strictLinkedOnly"])
PY
echo "Verified $PWD"
