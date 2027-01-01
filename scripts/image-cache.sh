#!/usr/bin/env bash
# Takes what Go keeps between builds of the image out of Docker, or puts it in.
source "$(dirname "$0")/lib.sh"
mounts='--mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build'
case "$1" in
out)
  docker build --quiet . && docker build --quiet --target generators .
  docker build --no-cache --output type=local,dest=coverage/seed - <<END
FROM alpine:3.22 AS all
RUN $mounts mkdir -p /out/mod /out/build && cp -a /go/pkg/mod/. /out/mod && cp -a /root/.cache/go-build/. /out/build
FROM scratch
COPY --from=all /out /
END
  du -sh coverage/seed/*
  ;;
in)
  [ -d coverage/seed ] || exit 0
  docker build --quiet --no-cache --file - coverage/seed <<END
FROM alpine:3.22
RUN $mounts --mount=type=bind,target=/seed cp -a /seed/mod/. /go/pkg/mod && cp -a /seed/build/. /root/.cache/go-build
END
  rm -rf coverage/seed
  ;;
esac
