# syntax=docker/dockerfile:1

FROM golang:1.22-alpine AS builder

WORKDIR /src

COPY go.mod ./
COPY cmd ./cmd
COPY internal ./internal

RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/agent-log-analyzer ./cmd/agent-log-analyzer

FROM alpine:3.20

RUN addgroup -S analyzer && adduser -S -G analyzer analyzer \
    && mkdir -p /data /app/web \
    && chown -R analyzer:analyzer /data /app

WORKDIR /app

COPY --from=builder /out/agent-log-analyzer /usr/local/bin/agent-log-analyzer
COPY --chown=analyzer:analyzer web /app/web
COPY --chown=analyzer:analyzer testdata /app/testdata

USER analyzer

ENTRYPOINT ["/usr/local/bin/agent-log-analyzer"]
CMD ["help"]
