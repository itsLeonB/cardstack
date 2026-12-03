FROM golang:1.26.7-alpine AS build-stage

WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -buildvcs=false -ldflags='-w -s' \
    -o /api ./cmd/api
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -buildvcs=false -ldflags='-w -s' \
    -o /migrate ./cmd/job

FROM debian:bookworm-slim AS build-release-stage

RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates libvips-tools \
    && rm -rf /var/lib/apt/lists/*

WORKDIR /

COPY --from=build-stage /api /api
COPY --from=build-stage /migrate /migrate

EXPOSE 8080

USER 65532:65532

ENTRYPOINT ["/api"]
