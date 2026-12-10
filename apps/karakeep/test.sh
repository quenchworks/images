#!/usr/bin/env bash
# Smoke test for a built karakeep image: tools/qw/internal/smoke/servers196.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke karakeep "$@"
