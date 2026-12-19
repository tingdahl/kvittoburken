#!/usr/bin/env bash
set -euo pipefail

# Packages a universal macOS Kvittoburken.app inside a compressed .dmg image.
# Run from the repository root after populating desktop/embedded_assets/.
# Optional future signing/notarization env vars:
#   APPLE_SIGNING_IDENTITY  - Developer ID Application identity for codesign
#   APPLE_NOTARY_PROFILE    - keychain profile name for xcrun notarytool submit

REPO_ROOT="$(pwd)"
VERSION="${VERSION:-$(git describe --tags --always 2>/dev/null || echo '0.0.0-dev')}"
PLIST_VERSION="${VERSION#v}"

STAGE_DIR="${REPO_ROOT}/dist/macos-stage"
APP_DIR="${STAGE_DIR}/Kvittoburken.app"
DMG_OUT="${REPO_ROOT}/dist/Kvittoburken-macos.dmg"

rm -rf "${STAGE_DIR}" "${DMG_OUT}"
mkdir -p "${APP_DIR}/Contents/MacOS" "${APP_DIR}/Contents/Resources" "${REPO_ROOT}/dist"

MACOS_MIN_VERSION="10.15"

echo "Building universal macOS binary (arm64 + amd64, min macOS ${MACOS_MIN_VERSION})..."

# Note: arm64 (Apple Silicon) technically requires macOS 11.0 minimum.
# macOS 10.15 (Catalina) only runs on amd64 (Intel).
MACOSX_DEPLOYMENT_TARGET="11.0" \
CGO_ENABLED=1 \
CGO_CFLAGS="-mmacosx-version-min=11.0" \
CGO_LDFLAGS="-mmacosx-version-min=11.0" \
GOWORK=off GOOS=darwin GOARCH=arm64 go -C "${REPO_ROOT}/desktop" build \
    -tags="embed_assets" \
    -ldflags="-w -s" \
    -o "${STAGE_DIR}/kvittoburken-arm64" .

MACOSX_DEPLOYMENT_TARGET="${MACOS_MIN_VERSION}" \
CGO_ENABLED=1 \
CGO_CFLAGS="-mmacosx-version-min=${MACOS_MIN_VERSION}" \
CGO_LDFLAGS="-mmacosx-version-min=${MACOS_MIN_VERSION}" \
GOWORK=off GOOS=darwin GOARCH=amd64 go -C "${REPO_ROOT}/desktop" build \
    -tags="embed_assets" \
    -ldflags="-w -s" \
    -o "${STAGE_DIR}/kvittoburken-amd64" .

lipo -create -output "${APP_DIR}/Contents/MacOS/Kvittoburken" \
    "${STAGE_DIR}/kvittoburken-arm64" \
    "${STAGE_DIR}/kvittoburken-amd64"
rm -f "${STAGE_DIR}/kvittoburken-arm64" "${STAGE_DIR}/kvittoburken-amd64"
chmod +x "${APP_DIR}/Contents/MacOS/Kvittoburken"

sed "s/__VERSION__/${PLIST_VERSION//\//\\/}/g" \
    "${REPO_ROOT}/desktop/packaging/macos/Info.plist.tmpl" > "${APP_DIR}/Contents/Info.plist"

if [ -n "${APPLE_SIGNING_IDENTITY:-}" ]; then
    echo "Signing Kvittoburken.app with identity: ${APPLE_SIGNING_IDENTITY}"
    codesign --deep --force --options runtime --sign "${APPLE_SIGNING_IDENTITY}" "${APP_DIR}"
fi

ln -s /Applications "${STAGE_DIR}/Applications"

echo "Creating compressed DMG at ${DMG_OUT}..."
hdiutil create \
    -volname "Kvittoburken" \
    -srcfolder "${STAGE_DIR}" \
    -ov \
    -format UDZO \
    "${DMG_OUT}"

if [ -n "${APPLE_SIGNING_IDENTITY:-}" ]; then
    codesign --force --sign "${APPLE_SIGNING_IDENTITY}" "${DMG_OUT}"
    if [ -n "${APPLE_NOTARY_PROFILE:-}" ]; then
        echo "Submitting DMG for notarization..."
        xcrun notarytool submit "${DMG_OUT}" --keychain-profile "${APPLE_NOTARY_PROFILE}" --wait
        xcrun stapler staple "${DMG_OUT}"
    fi
fi

rm -rf "${STAGE_DIR}"
echo "Built ${DMG_OUT}"
