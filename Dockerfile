# syntax=docker/dockerfile:1

FROM golang:1.24-alpine AS builder
WORKDIR /src

ARG GOPROXY

COPY go.mod go.sum ./
RUN go mod download

COPY . .

ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" \
      -o /out/p2page-server ./cmd/p2page-server \
 && CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" \
      -o /out/p2page-client ./cmd/p2page-client

FROM alpine:3.22 AS runtime
RUN apk add --no-cache ca-certificates tzdata \
 && addgroup -S -g 10001 p2page \
 && adduser -S -D -H -u 10001 -G p2page p2page

FROM runtime AS server
RUN mkdir -p /var/lib/p2page \
 && chown p2page:p2page /var/lib/p2page

COPY --from=builder /out/p2page-server /usr/local/bin/p2page-server

USER p2page
ENV P2PAGE_LISTEN=0.0.0.0:8000 \
    P2PAGE_DATA_DIR=/var/lib/p2page
EXPOSE 8000
VOLUME ["/var/lib/p2page"]
HEALTHCHECK --interval=30s --timeout=5s --start-period=5s --retries=3 \
  CMD wget -q -O /dev/null http://127.0.0.1:8000/healthz || exit 1
ENTRYPOINT ["/usr/local/bin/p2page-server"]

FROM runtime AS client
COPY --from=builder /out/p2page-client /usr/local/bin/p2page-client

USER p2page
ENTRYPOINT ["/usr/local/bin/p2page-client"]
