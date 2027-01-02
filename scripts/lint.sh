#!/usr/bin/env bash
# Checks style, common mistakes, and that generated code is up to date.
source "$(dirname "$0")/lib.sh"

# In a document or a style sheet nothing else would notice a conflict that was left.
if git grep -nIE '^(<{7}|>{7}|\|{7}) '; then echo "a conflict is left in these lines"; exit 1; fi

golangci-lint run ./...
buf lint
go mod tidy -diff

fresh="$(mktemp -d)"
trap 'rm -rf "$fresh"' EXIT
# buf starts one of these for each part at once. With nothing in the build cache each would
# build the tool and could start it while another still writes it, so each is built first.
go tool -n protoc-gen-go > /dev/null
go tool -n protoc-gen-connect-go > /dev/null
buf generate --output "$fresh"
diff -r gen "$fresh/gen" || { echo "generated code is out of date: run make generate"; exit 1; }
