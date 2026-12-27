#!/usr/bin/env bash
# Installs the exact lint and generator versions this repository uses, for
# Linux on x86-64.
source "$(dirname "$0")/lib.sh"

bin="$(go env GOPATH)/bin"
mkdir -p "$bin"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

curl -fsSL -o "$work/lint.tar.gz" https://github.com/golangci/golangci-lint/releases/download/v2.16.0/golangci-lint-2.16.0-linux-amd64.tar.gz
echo "9bb2f6f4a1d527a30f4dbf185efcb6435e86578f3bef62eb0a476467ca15e758  $work/lint.tar.gz" | sha256sum --check --quiet
tar -xzf "$work/lint.tar.gz" -C "$work" --strip-components=1
install -m 755 "$work/golangci-lint" "$bin/"

curl -fsSL -o "$work/buf" https://github.com/bufbuild/buf/releases/download/v1.76.0/buf-Linux-x86_64
echo "a5207dc47826c273d84ce310b803e802c44d5de7d00e999ab3f240905696a0b8  $work/buf" | sha256sum --check --quiet
install -m 755 "$work/buf" "$bin/"
