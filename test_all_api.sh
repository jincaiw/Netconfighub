#!/usr/bin/env sh
# Exercise the real API and embedded browser UI against disposable storage.
# Never change admin accounts or device IDs on an operator's running instance.
set -eu
cd "$(dirname "$0")"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
trap 'exit 1' INT TERM HUP
export NCH_E2E_ROUTES="$work/routes"
make e2e
node web/e2e/check-routes.mjs "$NCH_E2E_ROUTES"
