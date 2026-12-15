#!/usr/bin/env bash
# Smoke test for a built atuin image: tools/qw/internal/smoke/atuin.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke atuin "$@"
