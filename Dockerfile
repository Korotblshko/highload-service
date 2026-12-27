FROM golang:1.22-alpine AS build
WORKDIR /app
COPY go.mod ./
COPY *.go ./
RUN go mod tidy && go test ./... && CGO_ENABLED=0 go build -o /service .
FROM alpine:3.20
RUN adduser -D -u 10001 app
COPY --from=build /service /service
USER app
EXPOSE 8080
CMD ["/service"]
