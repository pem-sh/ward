FROM golang:1.25-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /out/ward-server ./cmd/ward-server

FROM alpine:3.20
RUN adduser -D -u 10001 ward
COPY --from=build /out/ward-server /usr/local/bin/ward-server
USER ward
EXPOSE 8080
ENTRYPOINT ["ward-server"]
