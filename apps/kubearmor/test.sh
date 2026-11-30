#!/usr/bin/env bash
# Smoke test for a built KubeArmor daemon image: tools/qw/internal/smoke/servers161.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke kubearmor "$@"
