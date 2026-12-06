# syntax=docker/dockerfile:1
FROM --platform=$BUILDPLATFORM golang:1.26.11-alpine AS build
ARG TARGETOS TARGETARCH VERSION=dev
WORKDIR /src
ENV CGO_ENABLED=0 GOFLAGS=-trimpath
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN GOOS=$TARGETOS GOARCH=$TARGETARCH go build -ldflags "-s -w" -o /out/halo ./cmd/halo

FROM gcr.io/distroless/static-debian12:nonroot
ARG VERSION=dev
LABEL org.opencontainers.image.title="halo-go" \
      org.opencontainers.image.description="Lightweight Go rewrite of the Halo 1.6 blog (same database, anatole theme, halo-admin)" \
      org.opencontainers.image.licenses="GPL-3.0-only" \
      org.opencontainers.image.source="https://github.com/NotWaste/halo-go" \
      org.opencontainers.image.version="$VERSION"
COPY --from=build /out/halo /halo
COPY LICENSE NOTICE /usr/share/doc/halo-go/
# /data is the legacy Halo work dir; attachments live in /data/upload (must be writable by uid 65532)
ENV HALO_ADDR=:8090 HALO_WORK_DIR=/data GOMEMLIMIT=200MiB
VOLUME /data
EXPOSE 8090
USER 65532:65532
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 CMD ["/halo", "healthcheck"]
ENTRYPOINT ["/halo"]
