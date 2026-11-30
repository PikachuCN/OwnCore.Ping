# syntax=docker/dockerfile:1

FROM node:22-alpine AS frontend-builder
WORKDIR /src/frontend
COPY frontend/package*.json ./
RUN npm ci --no-audit --no-fund || npm install --no-audit --no-fund
COPY frontend/ ./
RUN npm run build

FROM golang:1.26-alpine AS backend-builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=frontend-builder /src/frontend/dist ./frontend/dist
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/owncore-ping ./cmd/owncore-ping

FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata iputils-ping traceroute
WORKDIR /app
COPY --from=backend-builder /out/owncore-ping /app/owncore-ping
RUN mkdir -p /app/data/geo
VOLUME ["/app/data"]
EXPOSE 8080
ENV OWNCORE_ADDR=:8080 \
    OWNCORE_DATA_DIR=/app/data
ENTRYPOINT ["/app/owncore-ping"]
