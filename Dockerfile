# syntax=docker/dockerfile:1

FROM golang:1.25-alpine AS builder
WORKDIR /src

RUN apk add --no-cache git ca-certificates

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/nuri-api ./cmd/api

FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata \
    && addgroup -S nuri \
    && adduser -S -G nuri nuri \
    && mkdir -p /data/media \
    && chown -R nuri:nuri /data

USER nuri
WORKDIR /app
COPY --from=builder /out/nuri-api /app/nuri-api

EXPOSE 8080
ENTRYPOINT ["/app/nuri-api"]
