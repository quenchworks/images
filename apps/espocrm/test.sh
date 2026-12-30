#!/usr/bin/env bash
# Smoke test for a built espocrm image: tools/qw/internal/smoke/espocrm.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke espocrm "$@"
