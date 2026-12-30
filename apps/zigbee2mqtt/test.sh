#!/usr/bin/env bash
# Smoke test for a built zigbee2mqtt image: tools/qw/internal/smoke/zigbee2mqtt.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke zigbee2mqtt "$@"
