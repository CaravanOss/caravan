# syntax=docker/dockerfile:1

FROM node:22-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN mkdir -p ../internal/ui && npm run build

FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/internal/ui/dist ./internal/ui/dist
ARG VERSION=dev
ARG COMMIT=unknown
RUN CGO_ENABLED=0 go build -trimpath \
    -ldflags "-s -w -X github.com/Ward-Oss/ward/internal/version.Version=${VERSION} -X github.com/Ward-Oss/ward/internal/version.Commit=${COMMIT}" \
    -o /ward ./cmd/ward

FROM alpine:3.22
RUN apk add --no-cache git openssh-client ca-certificates \
    && adduser -D -u 10001 ward
COPY --from=build /ward /usr/local/bin/ward
USER ward
WORKDIR /home/ward
ENV WARD_CONFIG=/etc/ward/ward.hcl
EXPOSE 8080
ENTRYPOINT ["ward"]
CMD ["agent"]
