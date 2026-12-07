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
    -ldflags "-s -w -X github.com/CaravanOss/caravan/internal/version.Version=${VERSION} -X github.com/CaravanOss/caravan/internal/version.Commit=${COMMIT}" \
    -o /caravan ./cmd/caravan

FROM alpine:3.22
RUN apk add --no-cache git openssh-client ca-certificates \
    && adduser -D -u 10001 caravan \
    && mkdir /data && chown caravan:caravan /data
COPY --from=build /caravan /usr/local/bin/caravan
USER caravan
WORKDIR /home/caravan
# Without CARAVAN_CONFIG, Caravan is configured in its web interface and keeps
# its configuration, encrypted secrets and Git mirrors in /data.
ENV CARAVAN_LISTEN=0.0.0.0:9090 \
    CARAVAN_DATA_DIR=/data
VOLUME /data
EXPOSE 9090
HEALTHCHECK --interval=30s --timeout=3s --start-period=10s \
    CMD wget -q -O /dev/null http://127.0.0.1:9090/healthz || exit 1
ENTRYPOINT ["caravan"]
CMD ["agent"]
