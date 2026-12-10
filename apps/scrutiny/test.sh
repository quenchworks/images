#!/usr/bin/env bash
# Smoke test for a built scrutiny image: tools/qw/internal/smoke/servers195.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke scrutiny "$@"
