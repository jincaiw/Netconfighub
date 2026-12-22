#!/usr/bin/env sh
set -eu

VERSION="${VERSION:-v0.1.11}"
case "$VERSION" in
  *[!a-zA-Z0-9._-]*|''|.*) echo "Invalid release version" >&2; exit 2 ;;
esac
ROOT="$(CDPATH='' cd -- "$(dirname -- "$0")/.." && pwd)"
DIST="$ROOT/dist"
NAME="netconfighub-$VERSION-linux-amd64"
mkdir -p "$DIST"
WORK="$(mktemp -d "$DIST/.package.XXXXXXXX")"
trap 'rm -rf "$WORK"' EXIT
trap 'exit 1' HUP INT TERM
STAGE="$WORK/$NAME"
mkdir -p "$STAGE/docs"

cd "$ROOT/web"
npm ci --prefer-offline --no-audit
npm run build

cd "$ROOT"
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build \
  -buildvcs=false \
  -trimpath \
  -ldflags="-s -w -X main.version=$VERSION" \
  -o "$STAGE/netconfighub" ./cmd/api

cp README.md README.zh-CN.md LICENSE RELEASE_NOTES.md "$STAGE/"
cp docs/architecture.zh-CN.md "$STAGE/docs/"
cp -R docs/images "$STAGE/docs/"
cp deploy/netconfighub.service "$STAGE/"
file "$STAGE/netconfighub"
go version -m "$STAGE/netconfighub"
if [ "$(uname -s)" = "Linux" ] && [ "$(uname -m)" = "x86_64" ]; then
  "$STAGE/netconfighub" -version
fi

cd "$WORK"
COPYFILE_DISABLE=1 tar -czf "$NAME.tar.gz" "$NAME"
if command -v sha256sum >/dev/null 2>&1; then
  sha256sum "$NAME.tar.gz" > "$NAME.tar.gz.sha256"
else
  shasum -a 256 "$NAME.tar.gz" > "$NAME.tar.gz.sha256"
fi
mv "$NAME.tar.gz" "$NAME.tar.gz.sha256" "$DIST/"
cat "$DIST/$NAME.tar.gz.sha256"
