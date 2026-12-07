#!/usr/bin/env bash
# Smoke test for a built goatcounter image: tools/qw/internal/smoke/servers164.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke goatcounter "$@"
