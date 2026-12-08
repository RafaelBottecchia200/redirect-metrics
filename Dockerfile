FROM golang:1.25.5-alpine AS build
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY cmd cmd
COPY internal internal
RUN CGO_ENABLED=0 go build -trimpath -o /redirect ./cmd/redirect

FROM alpine:3.23
WORKDIR /app
COPY --from=build /redirect /usr/local/bin/redirect
COPY web web
ENV ADDR=:8080
USER 10001
EXPOSE 8080
ENTRYPOINT ["redirect"]
