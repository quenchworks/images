#!/usr/bin/env bash
# Smoke test for a built Passbolt image: tools/qw/internal/smoke/passbolt.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke passbolt "$@"
