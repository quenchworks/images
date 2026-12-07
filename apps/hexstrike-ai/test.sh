#!/usr/bin/env bash
# Smoke test for a built hexstrike-ai image: tools/qw/internal/smoke/servers165.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke hexstrike-ai "$@"
