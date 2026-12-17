#!/usr/bin/env bash
# Smoke test for a built immich-machine-learning image: tools/qw/internal/smoke/immich-machine-learning.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke immich-machine-learning "$@"
