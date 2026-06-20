# Build the manager binary
FROM portal.works.prod.sbt:8999/sbt_docker/ci90000182_sydevops/images_hub/golang-builder:1.26.1-alpine3.22 AS builder
ARG TARGETOS
ARG TARGETARCH

WORKDIR /workspace

# Copy the Go Modules manifests
COPY go.mod go.mod
COPY go.sum go.sum

# Copy the Go source
COPY api/ api/
COPY cmd/ cmd/
COPY internal/ internal/
COPY pkg/ pkg/
COPY vendor/ vendor/

# Build
RUN CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH} go build -mod vendor -a -o manager cmd/main.go

FROM portal.works.prod.sbt:8999/sbt_docker/ci90000182_sydevops/images_hub/sberlinux-9-x86_64-minimal:9.6.2-640_20251101.0
WORKDIR /
COPY --from=builder /workspace/manager .
USER 65532:65532

ENTRYPOINT ["/manager"]
