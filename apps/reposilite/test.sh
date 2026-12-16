#!/usr/bin/env bash
# Smoke test for a built reposilite image: tools/qw/internal/smoke/reposilite.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke reposilite "$@"
