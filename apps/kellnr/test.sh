#!/usr/bin/env bash
# Smoke test for a built kellnr image: tools/qw/internal/smoke/kellnr.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke kellnr "$@"
