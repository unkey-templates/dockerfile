# syntax=docker/dockerfile:1

# Pixelbox pairs a static Go binary with the libwebp CLI tools.
# Stage 1 compiles the API. Stage 2 is a small Alpine image that
# runs that binary as a non-root user next to cwebp and dwebp.

FROM golang:1.27.5-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS build

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN CGO_ENABLED=0 GOOS=linux go build \
    -trimpath \
    -ldflags="-s -w" \
    -o /out/pixelbox \
    ./cmd/pixelbox

FROM alpine:3.25.1@sha256:deacde40308b959536d03736c06b3d40e090189155a25fe244ec5c606cf9dc2e

RUN apk add --no-cache \
        ca-certificates \
        tzdata \
        libwebp-tools \
    && cwebp -version \
    && dwebp -version \
    && addgroup -g 10001 -S app \
    && adduser -S -D -H -u 10001 -G app -h /app -s /sbin/nologin appuser \
    && mkdir -p /app \
    && chown appuser:app /app

WORKDIR /app

COPY --from=build --chown=appuser:app /out/pixelbox /app/pixelbox

USER appuser

ENV PORT=8080
EXPOSE 8080

LABEL org.opencontainers.image.title="Pixelbox" \
      org.opencontainers.image.description="Image inspection, conversion, and QR codes. Static Go binary plus libwebp-tools." \
      org.opencontainers.image.source="https://github.com/unkey-templates/dockerfile" \
      org.opencontainers.image.url="https://github.com/unkey-templates/dockerfile" \
      org.opencontainers.image.licenses="MIT" \
      org.opencontainers.image.vendor="Unkey"

# The same binary answers the health check, so this stage does not install curl or wget.
HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
    CMD ["/app/pixelbox", "-healthcheck"]

ENTRYPOINT ["/app/pixelbox"]
