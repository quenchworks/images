#!/usr/bin/env bash
# Smoke test for a built undrain image: tools/qw/internal/smoke/undrain.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke undrain "$@"
