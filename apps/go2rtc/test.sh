#!/usr/bin/env bash
# Smoke test for a built go2rtc image: tools/qw/internal/smoke/go2rtc.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke go2rtc "$@"
