FROM golang:1.21-alpine AS build
WORKDIR /app
COPY go.mod go.sum ./
COPY main.go ./
RUN go build -o backend .

FROM alpine:3.18
WORKDIR /app
COPY --from=build /app/backend .
EXPOSE 8081
ENTRYPOINT ["./backend"]
