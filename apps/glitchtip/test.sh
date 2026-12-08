#!/usr/bin/env bash
# Smoke test for a built glitchtip image: tools/qw/internal/smoke/servers181.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke glitchtip "$@"
