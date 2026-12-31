FROM golang:1.22-alpine AS builder

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY *.go ./
RUN go build -o cryptosignals .

FROM alpine:3.19
RUN addgroup -S appgroup && adduser -S appuser -G appgroup

WORKDIR /app
COPY --from=builder /src/cryptosignals /app/cryptosignals
COPY signals.db ./signals.db  # optional persistent DB

USER appuser

EXPOSE 8080
ENTRYPOINT ["/app/cryptosignals"]
