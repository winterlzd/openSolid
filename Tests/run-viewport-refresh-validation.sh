#!/usr/bin/env bash
set -euo pipefail
ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
CACHE_DIR="${OPEN_SOLID_CACHE_DIR:-$(cd "$ROOT_DIR/.." && pwd)/.openSolid-cache}"
PRODUCT_DIR="${OPEN_SOLID_DERIVED_DATA_DIR:-$CACHE_DIR/DerivedData}/Build/Products/Debug/openSolid.app"
FRAMEWORKS_DIR="${OPEN_SOLID_TEST_FRAMEWORKS_DIR:-$PRODUCT_DIR/Contents/Frameworks}"
RESOURCES_DIR="${OPEN_SOLID_TEST_RESOURCES_DIR:-$PRODUCT_DIR/Contents/Resources}"
VALIDATION_DIR="$(mktemp -d "${TMPDIR:-/tmp}/opensolid-viewport-check.XXXXXX")"
VALIDATION_APP="$VALIDATION_DIR/ViewportValidation.app/Contents"
if [[ -z "${DEVELOPER_DIR:-}" && -d /Volumes/Software2/Xcode.app/Contents/Developer ]]; then
    export DEVELOPER_DIR=/Volumes/Software2/Xcode.app/Contents/Developer
fi
if [[ ! -d "$FRAMEWORKS_DIR" ]] || [[ -z "${OPEN_SOLID_TEST_RESOURCES_DIR:-}" && ! -f "$RESOURCES_DIR/default.metallib" ]]; then
    echo "请先从项目根目录运行 ./build-dmg.sh --configuration Debug。" >&2
    exit 1
fi
mkdir -p "$VALIDATION_APP/MacOS"
ln -s "$FRAMEWORKS_DIR" "$VALIDATION_APP/Frameworks"
if [[ -d "$RESOURCES_DIR" ]]; then
    ln -s "$RESOURCES_DIR" "$VALIDATION_APP/Resources"
fi
cat > "$VALIDATION_APP/Info.plist" <<'PLIST'
<?xml version="1.0"?><plist version="1.0"><dict><key>CFBundleExecutable</key><string>ViewportValidation</string><key>CFBundleIdentifier</key><string>local.opensolid.viewport.validation</string><key>CFBundlePackageType</key><string>APPL</string></dict></plist>
PLIST
sed '/^#Preview {/,$d' "$ROOT_DIR/openSolid/ContentView.swift" > "$VALIDATION_DIR/ContentValidation.swift"
cat "$ROOT_DIR/Tests/ViewportRefreshValidation.swift" >> "$VALIDATION_DIR/ContentValidation.swift"
sed 's/@main struct MyApp/struct MyApp/' "$ROOT_DIR/openSolid/MyApp.swift" > "$VALIDATION_DIR/MenuValidation.swift"
SDK_DIR="${OPEN_SOLID_TEST_SDK_PATH:-$(xcrun --sdk macosx --show-sdk-path)}"
xcrun swiftc -sdk "$SDK_DIR" -module-cache-path "$CACHE_DIR/DomainTestModuleCache" \
    "$ROOT_DIR"/openSolid/Domain/*.swift "$ROOT_DIR"/openSolid/ImportExport/*.swift "$ROOT_DIR/openSolid/Geometry/GeometryService.swift" \
    "$ROOT_DIR/openSolid/MetalCADViewport.swift" "$VALIDATION_DIR/MenuValidation.swift" "$VALIDATION_DIR/ContentValidation.swift" \
    -Xlinker -rpath -Xlinker @executable_path/../Frameworks -o "$VALIDATION_APP/MacOS/ViewportValidation"
"$VALIDATION_APP/MacOS/ViewportValidation"
