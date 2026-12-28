FROM docker.io/library/golang:1.22-alpine AS builder

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/bot .

FROM docker.io/library/alpine:3.21

RUN apk add --no-cache ca-certificates tzdata && mkdir -p /app/data

WORKDIR /app
COPY --from=builder /out/bot /app/bot

ENTRYPOINT ["/app/bot"]
CMD ["-config", "/app/config.toml"]
