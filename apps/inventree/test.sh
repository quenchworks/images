#!/usr/bin/env bash
# Smoke test for a built InvenTree image: tools/qw/internal/smoke/inventree.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke inventree "$@"
