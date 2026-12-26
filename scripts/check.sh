#!/usr/bin/env bash
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$REPO_ROOT"

echo "==> [1/5] gofmt"
unformatted="$(gofmt -l .)"
if [ -n "$unformatted" ]; then
  echo "ERROR: Unformatted Go files:"
  echo "$unformatted"
  exit 1
fi

echo "==> [2/5] Boundary & no-os.Exit check"
if [ -d "internal" ]; then
  if grep -rnE --include='*.go' --exclude='*_test.go' '\bos\.Exit[[:space:]]*\(' internal/; then
    echo "ERROR: os.Exit is forbidden inside internal/"
    exit 1
  fi
fi

for dir in internal/syntax internal/matcher; do
  if [ -d "$dir" ]; then
    if grep -rnE --include='*.go' --exclude='*_test.go' '"(os/exec|k8s\.io/|github\.com/bailicode/kf/internal/runner)' "$dir"; then
      echo "ERROR: Pure package $dir must not import os/exec, k8s.io/, or internal/runner"
      exit 1
    fi
  fi
done

if [ -d "internal/config" ]; then
  if grep -rnE --include='*.go' --exclude='*_test.go' '"github\.com/bailicode/kf/internal/(runner|workflow)' internal/config; then
    echo "ERROR: internal/config must not import internal/runner or internal/workflow"
    exit 1
  fi
fi

echo "==> [3/5] go vet"
go vet ./...

echo "==> [4/5] go test"
if [ "${CGO_ENABLED:-}" != "0" ] && command -v cc >/dev/null 2>&1; then
  go test -race -count=1 ./...
else
  go test -count=1 ./...
fi

echo "==> [5/5] Static build"
tmp_bin="$(mktemp "${TMPDIR:-/tmp}/kf-check.XXXXXX")"
trap 'rm -f "$tmp_bin"' EXIT
CGO_ENABLED=0 go build -o "$tmp_bin" ./cmd/kf

echo "ALL CHECKS PASSED"
