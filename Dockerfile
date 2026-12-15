# syntax=docker/dockerfile:1

FROM golang:1.25-alpine AS builder
WORKDIR /src

RUN apk add --no-cache git ca-certificates tzdata

COPY go.mod go.sum ./
RUN go mod download

COPY cmd ./cmd
COPY internal ./internal
COPY migrations ./migrations
COPY docs ./docs
COPY demo-data ./demo-data

RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/mrta-api ./cmd/api
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/mrta-migrate ./cmd/migrate

FROM gcr.io/distroless/static-debian12:nonroot
WORKDIR /app

COPY --from=builder /usr/share/zoneinfo /usr/share/zoneinfo
COPY --from=builder /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=builder /out/mrta-api /app/mrta-api
COPY --from=builder /out/mrta-migrate /app/mrta-migrate
COPY --from=builder /src/migrations /app/migrations
COPY --from=builder /src/docs /app/docs
COPY --from=builder /src/demo-data /app/demo-data

ENV APP_ENV=dev \
    HTTP_ADDR=:8080 \
    DATA_SOURCE=demo \
    AUTH_MODE=dev \
    DEMO_DATA_DIR=/app/demo-data \
    DATA_DICTIONARY_CSV=/app/docs/data-dictionary-columns.csv \
    TZ=Asia/Bangkok

EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/app/mrta-api"]
