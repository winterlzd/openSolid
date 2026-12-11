#!/bin/bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
CACHE_ROOT="${OPEN_SOLID_CACHE_DIR:-$(cd "$ROOT_DIR/.." && pwd)/.openSolid-cache}"
BUILD_DIR="${OPEN_SOLID_GEOMETRY_BUILD_DIR:-$CACHE_ROOT/OCCT/7.9.3}"
OCCT_VERSION="7.9.3"
OCCT_ARCHIVE_SHA256="5ecf094ec6b12d5413dfb851d8c3590c354058aee556e32e408bdfbf8c357d57"
OCCT_ARCHIVE_URL="https://github.com/Open-Cascade-SAS/OCCT/archive/refs/tags/V7_9_3.tar.gz"
APP_BUNDLE="${1:-}"
BUILD_JOBS="${OPEN_SOLID_BUILD_JOBS:-4}"

if ! command -v cmake >/dev/null 2>&1; then
    echo "需要 CMake 3.20 或更高版本。Apple Silicon 上可运行：brew install cmake" >&2
    exit 2
fi
if ! command -v xcrun >/dev/null 2>&1; then
    echo "找不到 Xcode 工具链，请先安装完整 Xcode。" >&2
    exit 2
fi

mkdir -p "$BUILD_DIR/downloads" "$BUILD_DIR/source" "$BUILD_DIR/occt" "$BUILD_DIR/bridge"
ARCHIVE="$BUILD_DIR/downloads/occt-${OCCT_VERSION}.tar.gz"
if [[ ! -f "$ARCHIVE" ]]; then
    curl -fL --retry 3 "$OCCT_ARCHIVE_URL" -o "$ARCHIVE"
fi
ACTUAL_SHA256="$(shasum -a 256 "$ARCHIVE" | awk '{print $1}')"
if [[ "$ACTUAL_SHA256" != "$OCCT_ARCHIVE_SHA256" ]]; then
    echo "OCCT ${OCCT_VERSION} 源码校验失败：${ACTUAL_SHA256}" >&2
    exit 3
fi

OCCT_SOURCE="$BUILD_DIR/source/OCCT-7_9_3"
if [[ ! -f "$OCCT_SOURCE/CMakeLists.txt" ]]; then
    tar -xzf "$ARCHIVE" -C "$BUILD_DIR/source"
fi
OCCT_INSTALL="$BUILD_DIR/install"

cmake -S "$OCCT_SOURCE" -B "$BUILD_DIR/occt" \
    -DCMAKE_BUILD_TYPE=Release \
    -DCMAKE_INSTALL_PREFIX="$OCCT_INSTALL" \
    -DCMAKE_OSX_ARCHITECTURES=arm64 \
    -DCMAKE_OSX_DEPLOYMENT_TARGET=27.0 \
    -DCMAKE_INSTALL_NAME_DIR=@rpath \
    -DBUILD_LIBRARY_TYPE=Shared \
    -DBUILD_MODULE_ApplicationFramework=OFF \
    -DBUILD_MODULE_DataExchange=OFF \
    -DBUILD_MODULE_DETools=OFF \
    -DBUILD_MODULE_Draw=OFF \
    -DBUILD_MODULE_FoundationClasses=ON \
    -DBUILD_MODULE_ModelingAlgorithms=OFF \
    -DBUILD_MODULE_ModelingData=ON \
    -DBUILD_MODULE_Visualization=OFF \
    '-DBUILD_ADDITIONAL_TOOLKITS=TKBO;TKPrim;TKTopAlgo;TKGeomAlgo;TKShHealing;TKMesh;TKDE;TKXSBase;TKDESTEP;TKDEIGES' \
    -DUSE_TCL=OFF -DUSE_TK=OFF -DUSE_FREETYPE=OFF -DUSE_OPENGL=OFF \
    -DINSTALL_TEST_CASES=OFF -DINSTALL_SAMPLES=OFF

cmake --build "$BUILD_DIR/occt" --target install --parallel "$BUILD_JOBS"

cmake -S "$ROOT_DIR/Geometry" -B "$BUILD_DIR/bridge" \
    -DCMAKE_BUILD_TYPE=Release \
    -DCMAKE_OSX_ARCHITECTURES=arm64 \
    -DCMAKE_OSX_DEPLOYMENT_TARGET=27.0 \
    -DCMAKE_PREFIX_PATH="$OCCT_INSTALL" \
    -DOpenCASCADE_DIR="$OCCT_INSTALL/lib/cmake/opencascade" \
    -DCMAKE_INSTALL_PREFIX="$BUILD_DIR/bridge-install" \
    -DBUILD_TESTING=ON
cmake --build "$BUILD_DIR/bridge" --target install --parallel "$BUILD_JOBS"
ctest --test-dir "$BUILD_DIR/bridge" --output-on-failure

if [[ -n "$APP_BUNDLE" ]]; then
    FRAMEWORKS="$APP_BUNDLE/Contents/Frameworks"
    LICENSES="$APP_BUNDLE/Contents/Resources/ThirdPartyLicenses/OCCT"
    mkdir -p "$FRAMEWORKS" "$LICENSES"
    cp -L "$BUILD_DIR/bridge-install/lib/libOpenSolidGeometry.dylib" "$FRAMEWORKS/libOpenSolidGeometry.dylib"
    cp -L "$BUILD_DIR/bridge-install/lib/libOpenSolidGeometry.1.dylib" "$FRAMEWORKS/libOpenSolidGeometry.1.dylib"
    for toolkit in \
        TKernel TKMath TKG2d TKG3d TKGeomBase TKBRep TKGeomAlgo TKTopAlgo TKPrim TKBO TKBool TKShHealing TKMesh \
        TKHLR TKService TKV3d TKCDF TKLCAF TKCAF TKVCAF TKXCAF TKDE TKXSBase TKDESTEP TKDEIGES; do
        cp -L "$OCCT_INSTALL/lib/lib${toolkit}.7.9.dylib" "$FRAMEWORKS/lib${toolkit}.7.9.dylib"
    done
    cp "$OCCT_SOURCE/LICENSE_LGPL_21.txt" "$OCCT_SOURCE/OCCT_LGPL_EXCEPTION.txt" "$LICENSES/"
    cp "$OCCT_SOURCE/README.md" "$LICENSES/OCCT-README.md"
    echo "已将 OCCT ${OCCT_VERSION} 与许可证文件打包到：$APP_BUNDLE"
else
    echo "桥接库已构建。运行应用前，把 OCCT dylib 和 libOpenSolidGeometry.dylib 放入应用包 Contents/Frameworks。"
    echo "OCCT 运行库目录：$OCCT_INSTALL/lib"
    echo "桥接库路径：$BUILD_DIR/bridge-install/lib/libOpenSolidGeometry.dylib"
fi
