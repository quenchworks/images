#!/usr/bin/env bash
# Smoke test for a built Jotty image: tools/qw/internal/smoke/servers192.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke jotty "$@"
