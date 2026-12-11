#!/usr/bin/env bash
set -euo pipefail
ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
CACHE_DIR="${OPEN_SOLID_CACHE_DIR:-$(cd "$ROOT_DIR/.." && pwd)/.openSolid-cache}"
PRODUCT_DIR="${OPEN_SOLID_DERIVED_DATA_DIR:-$CACHE_DIR/DerivedData}/Build/Products/Debug/openSolid.app"
FRAMEWORKS_DIR="${OPEN_SOLID_TEST_FRAMEWORKS_DIR:-$PRODUCT_DIR/Contents/Frameworks}"
VALIDATION_DIR="$(mktemp -d "${TMPDIR:-/tmp}/opensolid-feature-check.XXXXXX")"
VALIDATION_APP="$VALIDATION_DIR/FeatureValidation.app/Contents"
if [[ -z "${DEVELOPER_DIR:-}" && -d /Volumes/Software2/Xcode.app/Contents/Developer ]]; then
    export DEVELOPER_DIR=/Volumes/Software2/Xcode.app/Contents/Developer
fi
if [[ ! -d "$FRAMEWORKS_DIR" ]]; then
    echo "请先从项目根目录运行 ./build-dmg.sh --configuration Debug。" >&2
    exit 1
fi
mkdir -p "$VALIDATION_APP/MacOS"
ln -s "$FRAMEWORKS_DIR" "$VALIDATION_APP/Frameworks"
cat > "$VALIDATION_APP/Info.plist" <<'PLIST'
<?xml version="1.0"?><plist version="1.0"><dict><key>CFBundleExecutable</key><string>FeatureValidation</string><key>CFBundleIdentifier</key><string>local.opensolid.feature.validation</string><key>CFBundlePackageType</key><string>APPL</string></dict></plist>
PLIST
sed '/^#Preview {/,$d' "$ROOT_DIR/openSolid/ContentView.swift" > "$VALIDATION_DIR/ContentValidation.swift"
cat "$ROOT_DIR/Tests/FeatureCommandValidation.swift" >> "$VALIDATION_DIR/ContentValidation.swift"
sed 's/@main struct MyApp/struct MyApp/' "$ROOT_DIR/openSolid/MyApp.swift" > "$VALIDATION_DIR/MenuValidation.swift"
SDK_DIR="${OPEN_SOLID_TEST_SDK_PATH:-$(xcrun --sdk macosx --show-sdk-path)}"
xcrun swiftc -sdk "$SDK_DIR" -module-cache-path "$CACHE_DIR/DomainTestModuleCache" \
    "$ROOT_DIR"/openSolid/Domain/*.swift "$ROOT_DIR"/openSolid/ImportExport/*.swift "$ROOT_DIR/openSolid/Geometry/GeometryService.swift" \
    "$ROOT_DIR/openSolid/MetalCADViewport.swift" "$VALIDATION_DIR/MenuValidation.swift" "$VALIDATION_DIR/ContentValidation.swift" \
    -Xlinker -rpath -Xlinker @executable_path/../Frameworks -o "$VALIDATION_APP/MacOS/FeatureValidation"
"$VALIDATION_APP/MacOS/FeatureValidation"
echo "属性面板预览：/tmp/opensolid-feature-panels"
