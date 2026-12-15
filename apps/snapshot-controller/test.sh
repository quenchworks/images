#!/usr/bin/env bash
# Smoke test for a built snapshot-controller image: tools/qw/internal/smoke/servers7.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke snapshot-controller "$@"
