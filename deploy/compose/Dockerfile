FROM golang:1.26-alpine AS builder
WORKDIR /src
ENV GOTOOLCHAIN=auto
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /out/im ./cmd/im && \
    CGO_ENABLED=0 go build -o /out/migrate ./cmd/migrate && \
    CGO_ENABLED=0 go build -o /out/usersig ./scripts/usersig

FROM alpine:3.20
WORKDIR /app
RUN apk add --no-cache ca-certificates
COPY --from=builder /out/im /app/im
COPY --from=builder /out/migrate /app/migrate
COPY --from=builder /out/usersig /app/usersig
COPY configs/config.yaml /app/configs/config.yaml
EXPOSE 8080
ENTRYPOINT ["/app/im", "-config", "/app/configs/config.yaml"]
