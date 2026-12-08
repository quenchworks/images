#!/usr/bin/env bash
# Smoke test for a built Spoolman image: tools/qw/internal/smoke/servers189.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke spoolman "$@"
