#!/usr/bin/env bash
# readpb.sh — Decode a bokforing .pb or .pb.br file and print it as JSON.
#
# Usage:
#   scripts/readpb.sh <path/to/file.pb[.br]>
#
# Can be run from anywhere inside the repo.

set -euo pipefail

if [[ $# -lt 1 ]]; then
    echo "Usage: readpb.sh <file.pb[.br]>" >&2
    exit 1
fi

# Resolve the repo root regardless of where the script is called from.
REPO_ROOT="$(git rev-parse --show-toplevel)"

exec go run -C "${REPO_ROOT}/server" "${REPO_ROOT}/scripts/readpb.go" "$@"
