# The production image, for the server and for vantage points: the quittance binary, a bundle of CA certificates and nothing else.
# deploy/compose.yaml builds it; docs/deployment/self-hosting.md explains how to run it.
#
# Base images are pinned by the digest of their multi-platform index. The tag is only for the reader:
# change both together. Keep Go equal to go.mod and Node.js equal to .github/workflows/ci.yml.

FROM node:22.24.0-bookworm-slim@sha256:c88745c2d38bc82ba20d2bdfdb18423b1d2b8968dbcfc6dbae140044ed14b31e AS web
WORKDIR /src/web
COPY web/package.json web/pnpm-lock.yaml ./
# Corepack takes the version of pnpm from "packageManager" in package.json.
ENV COREPACK_ENABLE_DOWNLOAD_PROMPT=0
RUN corepack enable pnpm && pnpm install --frozen-lockfile
COPY web/ ./
RUN pnpm run build

FROM golang:1.27.5-bookworm@sha256:d545147393d9f53226bb60624f0f53a6173493c9d3eb456ec800e15b9152036e AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/web/dist/ web/dist/
# Shown by `quittance version` and /api/v1/meta. The build context has no .git, so the binary cannot
# record the commit itself; put it into VERSION, as `git describe --always` does.
ARG VERSION=""
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X 'main.version=${VERSION}'" -o /out/quittance ./cmd/quittance
# An empty directory for the state file of `quittance vantage`. A named volume gets its owner and mode from here.
RUN mkdir -p /out/state/var/lib/quittance && chmod 700 /out/state/var/lib/quittance

FROM scratch
# Needed to verify the certificates of checked hosts, of a database on another machine (sslmode=verify-full) and, for a vantage
# point, of the server.
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /out/quittance /quittance
COPY --from=build --chown=65532:65532 /out/state/ /
# The default, 127.0.0.1, cannot be reached from outside the container.
ENV QUITTANCE_LISTEN_ADDR=:8080
EXPOSE 8080
USER 65532:65532
ENTRYPOINT ["/quittance"]
CMD ["server"]
