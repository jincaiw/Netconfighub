#!/usr/bin/env sh
# Keep the original entry point while sharing one isolated API suite.
set -eu
exec sh "$(dirname "$0")/test_all_api.sh" "$@"
