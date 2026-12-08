#!/usr/bin/env bash
# Smoke test for a built Komodo Periphery image: tools/qw/internal/smoke/servers183.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke komodo-periphery "$@"
