#!/usr/bin/env bash
# Smoke test for a built smtp4dev image: tools/qw/internal/smoke/servers187.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke smtp4dev "$@"
