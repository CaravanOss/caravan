# syntax=docker/dockerfile:1

# The web interface and the binary are built on the build machine's own
# platform, then the binary is cross-compiled: multi-platform images build
# fast, without emulation.
FROM --platform=$BUILDPLATFORM node:22-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN mkdir -p ../internal/ui && npm run build

FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/internal/ui/dist ./internal/ui/dist
ARG TARGETOS TARGETARCH
ARG VERSION=dev
ARG COMMIT=unknown
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath \
    -ldflags "-s -w -X github.com/Ward-Oss/ward/internal/version.Version=${VERSION} -X github.com/Ward-Oss/ward/internal/version.Commit=${COMMIT}" \
    -o /ward ./cmd/ward

FROM alpine:3.22
RUN apk add --no-cache git openssh-client ca-certificates \
    && adduser -D -u 10001 ward \
    && mkdir /data && chown ward:ward /data
COPY --from=build /ward /usr/local/bin/ward
USER ward
WORKDIR /home/ward
# Without WARD_CONFIG, Ward is configured in its web interface and keeps
# its configuration, encrypted secrets and Git mirrors in /data.
ENV WARD_LISTEN=0.0.0.0:8080 \
    WARD_DATA_DIR=/data
VOLUME /data
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=3s --start-period=10s \
    CMD wget -q -O /dev/null http://127.0.0.1:8080/healthz || exit 1
ENTRYPOINT ["ward"]
CMD ["agent"]
