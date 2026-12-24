#!/usr/bin/env bash
# Smoke test for a built Fider image: tools/qw/internal/smoke/fider.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke fider "$@"
