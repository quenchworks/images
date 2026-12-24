#!/usr/bin/env bash
# ============================================================================
# Local build pipeline for ONE QuenchWorks image.
# Replaces the GitHub Actions build for the (private) images repo: apko builds
# the multi-arch image (from-source apps build their package with melange
# first), Trivy enforces the 0-CVE gate, then the published index is
# cosign-signed and attested (SBOM + SLSA provenance) with a LOCAL KEY.
#
# Usage:  scripts/build-image.sh <app> [version]
# Env:
#   ARCHES        arches to build           (default: x86_64,aarch64)
#   PUSH          1=publish+sign  0=build+scan only   (default: 1)
#   COSIGN_KEY    cosign private key        (default: .secrets/cosign.key)
#   GHCR_OWNER    org                       (default: quenchworks)
# ============================================================================
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
APP="${1:?usage: build-image.sh <app> [version]}"
VERSION_ARG="${2:-}"
ARCHES="${ARCHES:-x86_64,aarch64}"
PUSH="${PUSH:-1}"
OWNER="${GHCR_OWNER:-quenchworks}"
GHCR="ghcr.io/${OWNER}/images/${APP}"
COSIGN_KEY="${COSIGN_KEY:-$ROOT/.secrets/cosign.key}"
APPDIR="$ROOT/apps/$APP"

# Route build temp to the big disk, NOT the small RAM-backed tmpfs at /tmp.
# melange's bubblewrap sandbox + cargo/go unpack large trees via mktemp (honors
# TMPDIR); on a 14G tmpfs two parallel heavy builds hit "no space left on
# device". /var/tmp lives on the main disk. Override with QUENCH_TMPDIR.
export TMPDIR="${QUENCH_TMPDIR:-/var/tmp/quench-build}"
mkdir -p "$TMPDIR"

[ -d "$APPDIR" ]            || { echo "❌ no such app: apps/$APP"; exit 1; }
[ -f "$APPDIR/apko.yaml" ] || { echo "❌ apps/$APP/apko.yaml missing"; exit 1; }
cd "$APPDIR"

# --- per-app build config (uniform "pass the version from outside") ---------
# apps/<app>/build.conf may declare:  VERSIONS=(...)  and a  render <version>
# function that prints a sed program substituting that app's placeholders.
HAS_CONF=0
if [ -f build.conf ]; then
  # shellcheck disable=SC1091
  source ./build.conf
  HAS_CONF=1
fi

# --- version: explicit arg > build.conf newest > melange.yaml > catalog > latest
VERSION="$VERSION_ARG"
if [ -z "$VERSION" ] && [ "$HAS_CONF" = 1 ] && [ "${#VERSIONS[@]}" -gt 0 ]; then
  VERSION="${VERSIONS[$(( ${#VERSIONS[@]} - 1 ))]}"     # newest = last in the list
fi
if [ -z "$VERSION" ] && [ -f melange.yaml ]; then
  VERSION="$(awk '/^  version:/{print $2; exit}' melange.yaml)"
fi
if [ -z "$VERSION" ]; then
  VERSION="$(awk -v a="$APP" '$0 ~ "name: "a"$"{f=1} f&&/version:/{gsub(/[",]/,"");print $2;exit}' "$ROOT/catalog.yaml" 2>/dev/null || true)"
  [ -z "$VERSION" ] && VERSION="latest"
fi

# --- render placeholders, if any, via the app's render() --------------------
APKO=apko.yaml
MEL=melange.yaml
# Single awk process on purpose: the old `grep -v … | grep -q …` form raced with
# `set -o pipefail`, grep -q exits on first match, the upstream grep takes
# SIGPIPE (141), pipefail propagates it, and needs_render reports "no
# placeholders". Under load that silently fed melange the UNRENDERED
# melange.yaml ("invalid version __VER__"). No pipe, no SIGPIPE, no race.
needs_render() { awk '!/^[[:space:]]*#/ && /__[A-Z0-9_]+__/ { found = 1; exit } END { exit !found }' "$1" 2>/dev/null; }
if needs_render apko.yaml || { [ -f melange.yaml ] && needs_render melange.yaml; }; then
  if [ "$HAS_CONF" = 1 ] && declare -F render >/dev/null; then
    SED_PROG="$(render "$VERSION")"
    sed -e "$SED_PROG" apko.yaml > apko.rendered.yaml; APKO=apko.rendered.yaml
    [ -f melange.yaml ] && { sed -e "$SED_PROG" melange.yaml > melange.rendered.yaml; MEL=melange.rendered.yaml; }
  else
    echo "❌ apps/$APP has placeholders (e.g. __VER__) but no build.conf render(), add apps/$APP/build.conf."
    exit 2
  fi
fi

echo "🏗  $APP:$VERSION   arches=$ARCHES   push=$PUSH"

# --- from-source apps: build the package with melange ----------------------
if [ -f melange.yaml ]; then
  command -v melange >/dev/null || { echo "❌ melange not installed"; exit 1; }
  # busybox grep has no --include: it errors, and inside `if grep ...` or `! grep ...` a guard then always passes
  if ! grep -qE '^ +- grep *$' melange.yaml && grep -nE '^[^#]*\bgrep\b.* --(include|exclude)' melange.yaml; then
    echo "❌ melange.yaml: busybox grep has no --include/--exclude; use find ... -exec grep"; exit 1
  fi
  # the signing key stays outside the recipe dir: melange starts its workspace from this dir, so a
  # recipe that copies its workspace would ship the key (images#327). apko reads the .pub from here.
  KEY="${QW_MELANGE_KEY:-$HOME/.cache/quenchworks/melange.rsa}"
  [ -f "$KEY" ] || { mkdir -p "$(dirname "$KEY")" && melange keygen "$KEY" >/dev/null 2>&1; }
  cp "$KEY.pub" melange.rsa.pub
  rm -f melange.rsa
  if [[ "$ARCHES" == *aarch64* ]] && [ "$(uname -m)" != "aarch64" ]; then
    echo "🧬 registering qemu/binfmt for aarch64 emulation ..."
    docker run --privileged --rm tonistiigi/binfmt --install arm64 >/dev/null 2>&1 || true
  fi
  # ./packages is a LOCAL APK REPO, and apko resolves the HIGHEST version it finds
  # there. A leftover apk from a previous build at a DIFFERENT version therefore wins
  # over the one we are about to build, and the gate then scans an image the log header
  # says it is not scanning. This produced a false "0 fixable CVEs" for grafana on
  # 2026-08-27: a stale quench-grafana-13.2.0-r0.apk meant the gate scanned the hollow
  # 13.2.0 image while the run was nominally 13.1.4. Wipe the repo so only what this
  # run builds can be installed.
  rm -rf ./packages
  MELANGE_READY=1        # the per-arch loop below builds each arch just before it scans

  # Sibling apks: apko can install ANOTHER app's package from ./packages (the PHP apps
  # install quench-nginx@local). CI builds that sibling into ./packages first; without
  # the same step here the gate stopped at `nothing provides "quench-nginx"`. Build each
  # sibling at its newest version, as the CI workflows do.
  SIBLINGS=""
  for p in $(grep -vE '^\s*#' "$APKO" | grep -oE 'quench-[a-z0-9-]+@local' | sed 's/@local$//' | sort -u); do
    grep -qE "^\s*(- )?name: $p\s*$" "$MEL" && continue
    d="$(grep -lE "^  name: $p\s*$" "$ROOT"/apps/*/melange.yaml | head -1)"
    [ -n "$d" ] || { echo "❌ $p@local is built by no apps/*/melange.yaml"; exit 1; }
    SIBLINGS="$SIBLINGS $(basename "$(dirname "$d")")"
  done
fi

# --- 0-CVE gate: assemble and scan EVERY arch in $ARCHES -------------------
# This used to hardcode the NATIVE arch, which quietly made `ARCHES=aarch64 ...` a
# no-op for the gate: melange built the arm64 apk, then apko assembled and scanned
# x86_64 AGAIN, so the "0 fixable CVEs" line described the wrong image. Local
# both-arches verification was therefore not verifying the second arch at all.
# (CI was unaffected: its matrix runs each arch on a native runner, so every leg's
# scan was already correct.) Cross-arch scanning is fine -- Trivy analyses the tar
# statically and never executes it.
NATIVE="$(uname -m)"; [ "$NATIVE" = "arm64" ] && NATIVE="aarch64"
SCAN_ARCHES="${ARCHES//,/ }"
for SCAN_ARCH in $SCAN_ARCHES; do
# Build this arch's package immediately before assembling and scanning it, rather than
# building every arch up front. One melange invocation with a comma arch list shares the
# memory cap across concurrent legs, and on 2026-08-27 mimir came out of such a run with
# ONLY the aarch64 apk written while melange still exited 0 -- apko then failed with
# `nothing provides "quench-mimir"` for amd64. Per-arch keeps peak memory to one build
# and makes a missing package impossible to miss.
if [ "${MELANGE_READY:-0}" = 1 ]; then
  for s in $SIBLINGS; do
    echo "📦 melange build sibling $s ($SCAN_ARCH) ..."
    # Render beside the sibling's recipe (CI does the same) under a name no other
    # gate writes, so a concurrent gate of the sibling itself is not clobbered.
    sm="$ROOT/apps/$s/melange.sibling-$APP.yaml"
    ( cd "$ROOT/apps/$s"
      if [ -f build.conf ]; then
        source build.conf
        v="${VERSIONS[${#VERSIONS[@]}-1]}"
        # an app needing an older sibling line (gitlab-rails: ruby 3.4) names it in its build.conf
        # with sibling_line(), matching the line its CI workflow picks
        if declare -F sibling_line >/dev/null && l="$(sibling_line "$s")" && [ -n "$l" ]; then
          v="$(printf '%s\n' "${VERSIONS[@]}" | grep "^$l\." | tail -1)"
          [ -n "$v" ] || { echo "❌ sibling $s has no $l.x version"; exit 1; }
        fi
        # an app whose sibling must match its own version exactly (trivy-scanner: the trivy it wraps)
        # names it with sibling_version(), as its CI workflow renders the sibling at the matrix version
        if declare -F sibling_version >/dev/null && sv="$(sibling_version "$s" "$VERSION")" && [ -n "$sv" ]; then
          v="$sv"
        fi
        sed -e "$(render "$v")" melange.yaml > "$sm"
      else
        cp melange.yaml "$sm"
      fi )
    melange build "$sm" --arch "$SCAN_ARCH" --signing-key "$KEY" --out-dir ./packages \
      || { rm -f "$sm"; echo "❌ sibling $s failed to build for $SCAN_ARCH"; exit 1; }
    rm -f "$sm"
  done
  echo "📦 melange build ($SCAN_ARCH) ..."
  melange build "$MEL" --arch "$SCAN_ARCH" --signing-key "$KEY" --out-dir ./packages
  # melange has exited 0 while producing nothing for an arch; refuse to scan a stale or
  # foreign image rather than reporting a verdict for the wrong artifact.
  test -f "./packages/${SCAN_ARCH}/APKINDEX.tar.gz" || {
    echo "❌ melange produced no package index for $SCAN_ARCH; refusing to scan."
    exit 1
  }
fi
echo "🔎 apko build (scan tar, $SCAN_ARCH) ..."
apko build "$APKO" "$GHCR:scan" image.tar --arch "$SCAN_ARCH" > apko.build.log 2>&1 || {
  cat apko.build.log; exit 1;
}
# Belt to the braces above: confirm the local package apko installed is the version
# this run is building. Silent version drift here means the gate result belongs to a
# different image than the one being reported.
if [ -f melange.yaml ] && [ -n "${VERSION:-}" ]; then
  # The expected name and version come from the RENDERED melange file, not from
  # $VERSION. Most recipes stamp the package with the app version, but some build a
  # helper carrying its own (apps/python and apps/poetry build quench-pip-vendor-fix
  # 2.0.0), and comparing that against $VERSION refused a correct build. Reading the
  # recipe also makes the check stricter: it pins the NAME as well.
  want_name="$(awk '/^package:/{p=1;next} p&&/^  name:/{print $2;exit}' "$MEL")"
  # YAML may quote the version (scylladb renders `version: "2026.3.2"`); compare the value
  want_ver="$(awk '/^package:/{p=1;next} p&&/^  version:/{gsub(/["\047]/,"",$2); print $2;exit}' "$MEL")"
  inst="$(grep -oE "installing ${want_name} \(${want_ver}-r[0-9]+\)" apko.build.log | head -1 || true)"
  any="$(grep -oE 'installing quench-[a-z0-9._-]+ \([^)]+\)' apko.build.log | head -1 || true)"
  if [ -n "$any" ] && [ -z "$inst" ]; then
    echo "❌ apko installed '$any' but this run expects ${want_name} ${want_ver}."
    echo "   The gate would scan the wrong image. Refusing."
    exit 1
  fi
fi
echo "🛡  trivy 0-CVE gate ..."
# Per-app documented VEX clearance (OpenVEX): if apps/<app>/vex.openvex.json
# exists, feed it to Trivy so PROVEN false-positives (status: not_affected) are
# suppressed with an auditable justification. Scoped per-app -- apps without a
# vex file get an empty VEX_ARG and behave exactly as before.
VEX_ARG=()
if [ -f "$APPDIR/vex.openvex.json" ]; then
  # Validate BEFORE Trivy consumes it. This file removes findings from the gate that
  # is the entire product guarantee, so a malformed or unargued entry must fail the
  # build rather than silently suppress a real CVE. `qw vex` enforces: status is
  # not_affected only (never under_investigation), an OpenVEX justification value, and
  # an impact_statement that actually says how the claim was verified.
  echo "🔎 validating $APPDIR/vex.openvex.json ..."
  go -C "$ROOT/tools/qw" run . vex "$APP" || {
    echo "❌ VEX file rejected -- refusing to scan with it. Fix it or remove it."
    exit 1
  }
  VEX_ARG=(--vex "$APPDIR/vex.openvex.json")
fi
# --detection-priority comprehensive is REQUIRED, not optional: in the default
# "precise" mode Trivy drops language files that are owned by an OS package, so a
# from-source binary packaged into an apk (every Go/Rust/etc. app here) has its
# language module graph SKIPPED -- the scan then only covers the ~3 OS packages
# and reports a false-clean. Comprehensive keeps the gobinary/language analyzers,
# so the gate actually scans the app's own dependencies. Matches the per-app CI
# workflows that already set TRIVY_DETECTION_PRIORITY=comprehensive.
trivy image --input image.tar --exit-code 1 --ignore-unfixed \
  --severity CRITICAL,HIGH,MEDIUM,LOW --scanners vuln \
  --detection-priority comprehensive --quiet "${VEX_ARG[@]}"
echo "✅ 0 fixable CVEs ($SCAN_ARCH)"

# 0-CVE proves nothing about whether the image RUNS. CI builds and then runs
# apps/<app>/test.sh before publishing, so until now a wrong or stale assertion in
# that test -- or a genuinely unbootable image -- could only ever surface in CI,
# after a public window was already open. istiod and envoy-gateway both failed
# there while passing this gate cleanly. Run the same test.sh here, the same way CI
# invokes it (from the app dir), so a local gate means "0-CVE AND boots". Only for
# the arch matching the host: running a foreign-arch image under QEMU is slow and
# its timeouts are not representative.
#
# The second argument is NOT always the version. 204 of the 229 build workflows pass
# `${{ matrix.ver }}`, but 25 pass something else the test actually needs: a language
# major (`${major}`, `${m%%.*}`), a fixed interpreter line ("3.13", "8.4", "21"), or
# nothing at all. Passing the app version to those produces a boot FAILURE that is
# purely local, e.g. uv's test asserting `python3 --version` matches "Python 0.12.5"
# when 0.12.5 is uv's own version and the interpreter is 3.13.15. An app whose CI
# invocation differs defines boot_args() in build.conf, taking the version and
# echoing the WHOLE extra-argument list; undefined means the version, right for
# the other 204. It echoes a list rather than one value because gradle passes two
# ("${major}" "21") and jenkins-inbound-agent passes none, so the expansion below
# is deliberately unquoted. It is a function, not a variable, because build.conf
# is sourced BEFORE VERSION is known, so a variable could only hold a constant.
[ -e ./test.sh ] && [ ! -x ./test.sh ] && { echo "❌ test.sh is not executable: the boot test would be skipped (chmod +x apps/$APP/test.sh)"; exit 1; }
if [ "${BOOT:-1}" = "1" ] && [ -x ./test.sh ]; then
  host_arch="$(uname -m)"
  if [ "$SCAN_ARCH" = "$host_arch" ]; then
    echo "🚀 boot test ($SCAN_ARCH) ..."
    boot_out="$(docker load -i image.tar 2>&1)" || { echo "$boot_out"; exit 1; }
    # A tagged tar prints "Loaded image: repo:tag"; an untagged one prints
    # "Loaded image ID: sha256:...", and that id is a usable ref. Never reconstruct
    # the ref by hand -- take whatever docker load reports.
    boot_img="$(printf '%s\n' "$boot_out" \
      | sed -n -e 's/^Loaded image: //p' -e 's/^Loaded image ID: //p' | head -1)"
    [ -n "$boot_img" ] || {
      echo "❌ docker load produced no usable image ref:"; printf '%s\n' "$boot_out"; exit 1; }
    # one name per version: a second version built meanwhile must not replace this one
    docker tag "$boot_img" "$APP-boot:$VERSION"
    # Several tests create a scratch dir with `mktemp -d` and bind-mount it into the
    # container. This docker daemon refuses to share anything under /tmp ("mounts
    # denied: the path /tmp/tmp.XXXX is not shared from the host"), which fails the
    # test with docker's own exit 125 and looks exactly like a broken image. Point
    # mktemp at a path the daemon will mount. CI's runners share /tmp, so this only
    # matters locally; it is harmless there.
    BOOT_TMP="$HOME/.cache/quenchworks-boot-tmp"
    mkdir -p "$BOOT_TMP"
    boot_extra="$VERSION"
    if declare -F boot_args >/dev/null; then boot_extra="$(boot_args "$VERSION")"; fi
    # shellcheck disable=SC2086
    TMPDIR="$BOOT_TMP" ./test.sh "$APP-boot:$VERSION" $boot_extra || {
      echo "❌ boot test FAILED for $APP:$VERSION ($SCAN_ARCH) -- 0-CVE but does not run."
      exit 1
    }
    echo "✅ boot test passed ($SCAN_ARCH)"
  else
    echo "⏭  boot test skipped: $SCAN_ARCH image on a $host_arch host (CI covers it)"
  fi
fi
done

if [ "$PUSH" != "1" ]; then
  echo "⏭  PUSH=0, built + scanned only, not publishing."
  exit 0
fi

# --- publish: one image per arch, then merge into a multi-arch manifest -----
# Mirrors the old GitHub Actions flow: each arch is published to its own tag
# (:VERSION-amd64, :VERSION-arm64), then `crane index append` merges them into
# the version tag (:VERSION) as a single multi-platform manifest. apko publish
# is pure assembly, so per-arch publish needs no qemu (only melange did).
command -v cosign >/dev/null || { echo "❌ cosign not installed"; exit 1; }
command -v crane  >/dev/null || { echo "❌ crane not installed"; exit 1; }

arch_suffix() { case "$1" in x86_64) echo amd64;; aarch64) echo arm64;; *) echo "$1";; esac; }

IFS=',' read -ra ARCH_LIST <<< "$ARCHES"
PER_ARCH=()
for a in "${ARCH_LIST[@]}"; do
  [ -z "$a" ] && continue
  tag="$GHCR:$VERSION-$(arch_suffix "$a")"
  echo "⬆  apko publish $tag ($a) ..."
  apko publish "$APKO" "$tag" --arch "$a" >/dev/null
  PER_ARCH+=("$tag")
done

echo "🧩 crane index append → $GHCR:$VERSION (merged multi-arch manifest) ..."
MERGE_ARGS=()
for r in "${PER_ARCH[@]}"; do MERGE_ARGS+=( -m "$r" ); done
crane index append "${MERGE_ARGS[@]}" -t "$GHCR:$VERSION" >/dev/null

DIGEST="$(crane digest "$GHCR:$VERSION")"
REF="$GHCR@$DIGEST"
echo "   merged: $REF"
echo "   per-arch: ${PER_ARCH[*]}"

# --- sign + attest (key-based; no OIDC locally) ----------------------------
export COSIGN_PASSWORD="${COSIGN_PASSWORD:-$(cat "$ROOT/.secrets/cosign.password" 2>/dev/null || true)}"
echo "✍  cosign sign ..."
cosign sign --key "$COSIGN_KEY" --yes "$REF" >/dev/null
echo "📄 syft SBOM + cosign attest (spdxjson) ..."
syft "$REF" -o spdx-json=sbom.spdx.json -q
cosign attest --key "$COSIGN_KEY" --yes --type spdxjson --predicate sbom.spdx.json "$REF" >/dev/null
echo "🔗 SLSA provenance attest ..."
cat > provenance.json <<JSON
{
  "buildType": "https://quench-works.com/build/local/v1",
  "builder": { "id": "https://quench-works.com/local-builder" },
  "invocation": { "configSource": { "uri": "git+https://github.com/${OWNER}/images", "entryPoint": "apps/${APP}" } },
  "metadata": { "buildStartedOn": "$(date -u +%Y-%m-%dT%H:%M:%SZ)" }
}
JSON
cosign attest --key "$COSIGN_KEY" --yes --type slsaprovenance --predicate provenance.json "$REF" >/dev/null

echo "🎉 $APP:$VERSION  published + signed + attested → $REF"
