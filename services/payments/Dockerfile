# ---------- build stage ----------
FROM golang:1.23-alpine AS build
WORKDIR /src
COPY go.mod ./
RUN go mod download || true
COPY . .
RUN go mod tidy
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o /out/svc .

# ---------- runtime ----------
FROM alpine:3.20
RUN apk add --no-cache ca-certificates && adduser -D -u 10001 app
COPY --from=build /out/svc /usr/local/bin/svc
USER app
EXPOSE 8081
ENTRYPOINT ["/usr/local/bin/svc"]
