FROM golang:1-alpine AS build
WORKDIR /src
COPY go.mod main.go ./
RUN CGO_ENABLED=0 go build -o /hook-dispatch .
FROM alpine:3
RUN apk add --no-cache ca-certificates
COPY --from=build /hook-dispatch /usr/local/bin/hook-dispatch
USER 65532:65532
ENV LISTEN_ADDR=0.0.0.0:8080
EXPOSE 8080
ENTRYPOINT ["hook-dispatch"]
