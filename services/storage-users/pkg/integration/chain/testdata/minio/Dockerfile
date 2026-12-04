# MinIO built from its official source (github.com/minio/minio, last commit 2026-02-12):
# the published images (docker.io/minio/minio, quay.io/minio/minio) can no longer be pulled.
# Used by TestPaso2 (IT-GSuM-07 to 20). Build: run-it.sh images
FROM quay.io/opencloudeu/golang-ci:1.26 AS build
ARG MINIO_VERSION=v0.0.0-20260212201848-7aac2a2c5b7c
RUN CGO_ENABLED=0 GOBIN=/out go install -trimpath -ldflags "-s -w" github.com/minio/minio@${MINIO_VERSION}

FROM docker.io/library/alpine:3.24
COPY --from=build /out/minio /usr/bin/minio
EXPOSE 9000
ENTRYPOINT ["/usr/bin/minio"]
CMD ["server", "/data"]
