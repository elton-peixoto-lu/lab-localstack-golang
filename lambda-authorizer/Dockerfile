# Build da Lambda em Go para runtime provided.al2 (Linux amd64)
FROM golang:1.21-alpine AS builder
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY main.go .
RUN GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -o bootstrap main.go

FROM alpine:3.19
RUN apk add --no-cache ca-certificates
COPY --from=builder /app/bootstrap /bootstrap
ENTRYPOINT ["/bootstrap"]
