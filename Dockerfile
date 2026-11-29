# syntax=docker/dockerfile:1
FROM golang:1.26.11-alpine AS go-base

FROM go-base AS minio-build
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOBIN=/out go install github.com/minio/minio@RELEASE.2025-10-15T17-29-55Z

FROM alpine:3.23 AS minio
RUN addgroup -S -g 65532 minio && adduser -S -u 65532 -G minio minio \
    && mkdir /data && chown minio:minio /data
COPY --from=go-base /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=minio-build /out/minio /usr/local/bin/minio
ENV HOME=/home/minio
USER minio
EXPOSE 9000 9001
ENTRYPOINT ["minio"]

FROM go-base AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -mod=readonly -trimpath -o /out/users-api .

FROM alpine:3.23 AS api
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /out/users-api /usr/local/bin/users-api
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["users-api"]
