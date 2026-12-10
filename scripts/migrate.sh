#!/usr/bin/env bash
set -euo pipefail

DIRECTION="${1:-up}"
go run ./cmd/migrate -direction="${DIRECTION}"
