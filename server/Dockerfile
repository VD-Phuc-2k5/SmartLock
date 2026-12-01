FROM golang:1.24-alpine AS build

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/smartlock-api ./cmd/api

FROM alpine:3.22
RUN apk add --no-cache ca-certificates && addgroup -S app && adduser -S -G app app
WORKDIR /app
RUN mkdir -p /app/data/captures && chown -R app:app /app/data
COPY --from=build /out/smartlock-api /usr/local/bin/smartlock-api
USER app
EXPOSE 3001
ENTRYPOINT ["/usr/local/bin/smartlock-api"]
