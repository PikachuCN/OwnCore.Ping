# syntax=docker/dockerfile:1

FROM --platform=$BUILDPLATFORM node:22-alpine AS frontend-builder
WORKDIR /src/frontend
COPY frontend/package*.json ./
RUN npm ci --no-audit --no-fund || npm install --no-audit --no-fund
COPY frontend/ ./
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS backend-builder
ARG TARGETOS=linux
ARG TARGETARCH
ARG VERSION=""
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=frontend-builder /src/frontend/dist ./frontend/dist
RUN set -eu; \
    LDFLAGS="-s -w"; \
    if [ -n "${VERSION}" ]; then LDFLAGS="${LDFLAGS} -X main.Version=${VERSION}"; fi; \
    CGO_ENABLED=0 GOOS="${TARGETOS}" GOARCH="${TARGETARCH}" \
    go build -trimpath -ldflags="${LDFLAGS}" -o /out/owncore-ping ./cmd/owncore-ping

FROM alpine:3.21
ARG VERSION=""
LABEL org.opencontainers.image.title="OwnCore.Ping Center" \
      org.opencontainers.image.description="Distributed server status, network quality, and route topology monitoring center" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.source="https://github.com/PikachuCN/OwnCore.Ping"
RUN apk add --no-cache ca-certificates tzdata iputils-ping traceroute
WORKDIR /app
COPY --from=backend-builder /out/owncore-ping /app/owncore-ping
RUN mkdir -p /app/data/geo
VOLUME ["/app/data"]
EXPOSE 8080
ENV OWNCORE_ADDR=:8080 \
    OWNCORE_DATA_DIR=/app/data
ENTRYPOINT ["/app/owncore-ping"]
