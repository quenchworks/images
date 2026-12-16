#!/usr/bin/env bash
# Smoke test for a built janusgraph image: tools/qw/internal/smoke/janusgraph.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke janusgraph "$@"
