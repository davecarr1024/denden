FROM golang:1.26-alpine AS build
WORKDIR /src

# Dependencies change rarely, so they get a layer of their own.
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download

COPY . .
# Extra `go build` flags. The container tests use them to measure coverage.
ARG GO_BUILD_FLAGS=""
# The commit being built, which every attempt records. The build cannot see
# .git, so whoever builds a copy to rely on says it with --build-arg.
ARG DENDEN_COMMIT=""
# GO_BUILD_FLAGS is unquoted because it holds several flags.
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath ${GO_BUILD_FLAGS} \
    -ldflags "-X github.com/davecarr1024/denden/internal/build.commit=${DENDEN_COMMIT}" -o /denden ./cmd/denden

# What makes code from contract files, in the versions that go.mod names. Only the
# writer needs it.
FROM build AS generators
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -o /generators/ \
    google.golang.org/protobuf/cmd/protoc-gen-go connectrpc.com/connect/cmd/protoc-gen-connect-go

# A worker that can also ask Claude, through an unmodified Claude Code.
FROM node:22-slim AS claude
# The writer keeps the files that it changes in a workspace of git, and has buf make the
# code that belongs to a changed contract file.
RUN apt-get update && apt-get install --yes --no-install-recommends git && rm -rf /var/lib/apt/lists/*
RUN npm install --global @anthropic-ai/claude-code@2.1.358 @bufbuild/buf@1.76.0 && npm cache clean --force
ENV DISABLE_AUTOUPDATER=1
# Without these, the worker could not download repositories.
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=generators /generators/ /usr/local/bin/
COPY --from=build /denden /denden
USER node
ENTRYPOINT ["/denden"]
CMD ["work"]

# A worker that reviews changes, asking Codex through an unmodified Codex CLI
# under a ChatGPT plan login. It needs git to read what it reviews. The feature
# names that turn Codex's tools off are its own, so the version is pinned.
FROM node:22-slim AS codex
RUN apt-get update && apt-get install --yes --no-install-recommends git ca-certificates && \
    rm -rf /var/lib/apt/lists/*
RUN npm install --global @openai/codex@0.180.0 @bufbuild/buf@1.76.0 && npm cache clean --force
# The fallback writer uses the same controlled generators as the primary.
COPY --from=generators /generators/ /usr/local/bin/
# The login lives here, in a volume, which takes this owner when it is new.
ENV CODEX_HOME=/codex-home
RUN mkdir /codex-home && chown node:node /codex-home && chmod 700 /codex-home
COPY --from=build /denden /denden
USER node
ENTRYPOINT ["/denden"]
CMD ["work"]

# The worker that publishes changes to GitHub, which needs git.
FROM alpine:3.22 AS publisher
RUN apk add --no-cache git ca-certificates
COPY --from=build /denden /denden
USER nobody
ENTRYPOINT ["/denden"]
CMD ["publisher"]

# Everything else. The last stage is the one that is built by default.
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /denden /denden
EXPOSE 8080
ENTRYPOINT ["/denden"]
CMD ["serve"]
