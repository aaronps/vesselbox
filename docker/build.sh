#!/bin/bash
set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/.."

MAX_JOBS="${MAX_JOBS:-3}"
PLATFORMS="${PLATFORMS:-linux/amd64}"

ALL_TARGETS=(
  "vesselbox:latest"
  "vesselbox:dind"
  "alpine:3.24"
  "alpine:3.25"
  "debian:12"
  "debian:13"
  "ubuntu:22.04"
  "ubuntu:24.04"
  "ubuntu:26.04"
  "rockylinux:9"
  "rockylinux:10"
  "almalinux:10"
  "archlinux"
)

usage() {
  echo "Usage: $0 [--push] <image>... [-- <docker build args>...]" >&2
  echo "Available images: ${ALL_TARGETS[*]}" >&2
}

PUSH=0
requested=()
extra_args=()
parsing_options=1
for arg in "$@"; do
  if (( ! parsing_options )); then
    extra_args+=("$arg")
    continue
  fi
  case "$arg" in
    --push)
      PUSH=1
      ;;
    --)
      parsing_options=0
      ;;
    -*)
      echo "Unknown option: $arg" >&2
      usage
      exit 1
      ;;
    *)
      requested+=("$arg")
      ;;
  esac
done

if (( ${#requested[@]} == 0 )); then
  usage
  exit 1
fi

declare -A requested_seen=()
selected=()
for target in "${requested[@]}"; do
  valid=0
  for available in "${ALL_TARGETS[@]}"; do
    if [[ "$available" == "$target" ]]; then
      valid=1
      break
    fi
  done
  if (( ! valid )); then
    echo "Unknown image: $target" >&2
    usage
    exit 1
  fi
  if [[ -z "${requested_seen[$target]:-}" ]]; then
    requested_seen[$target]=1
    selected+=("$target")
  fi
done

image_spec() {
  local target="$1"
  case "$target" in
    "vesselbox:latest")
      IMAGE_REF="ghcr.io/aaronps/vesselbox/vesselbox:latest"
      IMAGE_CMD=(docker build . -f docker/vesselbox/Dockerfile)
      ;;
    "vesselbox:dind")
      IMAGE_REF="ghcr.io/aaronps/vesselbox/vesselbox:dind"
      IMAGE_CMD=(docker build . -f docker/vesselbox/Dockerfile --target dind)
      ;;
    "alpine:3.24")
      IMAGE_REF="ghcr.io/aaronps/vesselbox/alpine:3.24"
      IMAGE_CMD=(docker build docker/alpine3.24 --build-context src=src)
      ;;
    "alpine:3.25")
      IMAGE_REF="ghcr.io/aaronps/vesselbox/alpine:3.25"
      IMAGE_CMD=(docker build docker/alpine3.25 --build-context src=src)
      ;;
    "debian:12")
      IMAGE_REF="ghcr.io/aaronps/vesselbox/debian:12"
      IMAGE_CMD=(docker build docker/debian12 --build-context common=docker/common)
      ;;
    "debian:13")
      IMAGE_REF="ghcr.io/aaronps/vesselbox/debian:13"
      IMAGE_CMD=(docker build docker/debian13 --build-context common=docker/common)
      ;;
    "ubuntu:22.04")
      IMAGE_REF="ghcr.io/aaronps/vesselbox/ubuntu:22.04"
      IMAGE_CMD=(docker build docker/ubuntu22.04 --build-context common=docker/common)
      ;;
    "ubuntu:24.04")
      IMAGE_REF="ghcr.io/aaronps/vesselbox/ubuntu:24.04"
      IMAGE_CMD=(docker build docker/ubuntu24.04 --build-context common=docker/common)
      ;;
    "ubuntu:26.04")
      IMAGE_REF="ghcr.io/aaronps/vesselbox/ubuntu:26.04"
      IMAGE_CMD=(docker build docker/ubuntu26.04 --build-context common=docker/common)
      ;;
    "rockylinux:9")
      IMAGE_REF="ghcr.io/aaronps/vesselbox/rockylinux:9"
      IMAGE_CMD=(docker build docker/rockylinux9 --build-context common=docker/common)
      ;;
    "rockylinux:10")
      IMAGE_REF="ghcr.io/aaronps/vesselbox/rockylinux:10"
      IMAGE_CMD=(docker build docker/rockylinux10 --build-context common=docker/common)
      ;;
    "almalinux:10")
      IMAGE_REF="ghcr.io/aaronps/vesselbox/almalinux:10"
      IMAGE_CMD=(docker build docker/almalinux10 --build-context common=docker/common)
      ;;
    "archlinux")
      IMAGE_REF="ghcr.io/aaronps/vesselbox/archlinux:latest"
      IMAGE_CMD=(docker build docker/archlinux --build-context common=docker/common)
      ;;
  esac
}

LOG_DIR=$(mktemp -d)
RESULT_DIR="$LOG_DIR/results"
mkdir -p "$RESULT_DIR"
trap 'rm -rf "$LOG_DIR"' EXIT

run_job() {
  local target="$1"
  image_spec "$target"
  local ref="$IMAGE_REF"
  local -a cmd=("${IMAGE_CMD[@]}")
  local slug="${target//:/_}"
  local build_log="$LOG_DIR/${slug}.build.log"
  local push_log="$LOG_DIR/${slug}.push.log"
  local status_file="$RESULT_DIR/${slug}.status"

  local build_start
  build_start=$(date +%s)
  echo "=== [BUILD] $target"
  if ! "${cmd[@]}" ${extra_args[@]+"${extra_args[@]}"} --output "type=image,name=$ref" >"$build_log" 2>&1; then
    echo "=== [FAIL]  $target build"
    printf 'build=failed\npush=skipped\n' >"$status_file"
    cat "$build_log"
    return 1
  fi
  echo "build=ok" >"$status_file"
  echo "=== [BUILT] $target in $(( $(date +%s) - build_start ))s"

  # Reserved for image tests before pushing.
  if (( ! PUSH )); then
    echo "push=skipped" >>"$status_file"
    return 0
  fi

  local push_start
  push_start=$(date +%s)
  echo "=== [PUSH]  $target"
  if ! "${cmd[@]}" ${extra_args[@]+"${extra_args[@]}"} --platform "$PLATFORMS" \
      --output "type=registry,name=$ref,compression=zstd" >"$push_log" 2>&1; then
    echo "=== [FAIL]  $target push"
    echo "push=failed" >>"$status_file"
    cat "$push_log"
    return 1
  fi
  echo "push=ok" >>"$status_file"
  echo "=== [PUSHED] $target in $(( $(date +%s) - push_start ))s"
}

start=$(date +%s)
pids=()
for target in "${selected[@]}"; do
  while :; do
    active=$(jobs -rp | wc -l || true)
    (( active >= MAX_JOBS )) || break
    sleep 0.5
  done
  ( run_job "$target" ) &
  pids+=($!)
done

job_failed=0
for pid in "${pids[@]}"; do
  wait "$pid" || job_failed=1
done

failed=0
passed=0
echo
echo "=== REPORT ==="
for target in "${selected[@]}"; do
  slug="${target//:/_}"
  status_file="$RESULT_DIR/${slug}.status"
  build_status="unknown"
  push_status="unknown"
  if [[ -f "$status_file" ]]; then
    build_status=$(sed -n 's/^build=//p' "$status_file" | tail -n1 || true)
    push_status=$(sed -n 's/^push=//p' "$status_file" | tail -n1 || true)
  fi
  [[ -n "$build_status" ]] || build_status="unknown"
  [[ -n "$push_status" ]] || push_status="unknown"

  ok=0
  if [[ "$build_status" == "ok" ]]; then
    if (( PUSH )); then
      [[ "$push_status" == "ok" ]] && ok=1
    else
      ok=1
    fi
  fi

  if (( ok )); then
    passed=$((passed + 1))
    printf 'OK    %-18s build=%-7s push=%s\n' "$target" "$build_status" "$push_status"
  else
    failed=$((failed + 1))
    printf 'FAIL  %-18s build=%-7s push=%s\n' "$target" "$build_status" "$push_status"
  fi
done

elapsed=$(( $(date +%s) - start ))
if (( failed || job_failed )); then
  echo "=== $passed OK, $failed failed in ${elapsed}s"
  exit 1
fi
echo "=== ALL OK: $passed image(s) in ${elapsed}s"
