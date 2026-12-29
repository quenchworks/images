#!/usr/bin/env bash
# Smoke test for a built calico-calico image: tools/qw/internal/smoke/calico.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke calico-calico "$@"
