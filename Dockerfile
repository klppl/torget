# syntax=docker/dockerfile:1
FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags '-s -w' -o /out/salla ./cmd/salla

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/salla /salla
WORKDIR /data
VOLUME /data
EXPOSE 8080
ENTRYPOINT ["/salla"]
# The config file is optional; without it built-in defaults are used and the
# database is created in /data.
CMD ["-config", "/data/salla.toml"]
