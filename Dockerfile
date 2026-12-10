FROM golang:1.27-alpine AS builder

WORKDIR /src

RUN apk add --no-cache git ca-certificates

COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN CGO_ENABLED=0 GOOS=linux go build -o /out/api ./cmd/api && \
    CGO_ENABLED=0 GOOS=linux go build -o /out/mock-principal ./cmd/mock-principal && \
    CGO_ENABLED=0 GOOS=linux go build -o /out/migrate ./cmd/migrate

FROM alpine:3.21

WORKDIR /app

RUN apk add --no-cache ca-certificates wget

COPY --from=builder /out/api /app/api
COPY --from=builder /out/mock-principal /app/mock-principal
COPY --from=builder /out/migrate /app/migrate
COPY migrations /app/migrations
COPY scripts/seed.sql /app/scripts/seed.sql

EXPOSE 8080 8081
