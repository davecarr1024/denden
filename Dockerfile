FROM golang:1.26-alpine AS build
WORKDIR /src

# Dependencies change rarely, so they get a layer of their own.
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download

COPY . .
# Extra `go build` flags. The container tests use them to measure coverage.
ARG GO_BUILD_FLAGS=""
# GO_BUILD_FLAGS is unquoted because it holds several flags.
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath ${GO_BUILD_FLAGS} -o /denden ./cmd/denden

# A worker that can also ask Claude, through an unmodified Claude Code.
FROM node:22-slim AS claude
RUN npm install --global @anthropic-ai/claude-code@2.1.358 && npm cache clean --force
ENV DISABLE_AUTOUPDATER=1
# Without these, the worker could not download repositories.
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /denden /denden
USER node
ENTRYPOINT ["/denden"]
CMD ["work"]

# Everything else. The last stage is the one that is built by default.
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /denden /denden
EXPOSE 8080
ENTRYPOINT ["/denden"]
CMD ["serve"]
