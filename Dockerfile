# Build the manager binary
FROM golang:1.27.1 AS build
ARG TARGETOS
ARG TARGETARCH
ARG GOPROXY

WORKDIR /workspace

# Copy the go source
COPY go.mod go.sum ./
COPY api/ api/
COPY cmd/main.go cmd/main.go
COPY internal/ internal/
COPY test/ test/
COPY testdata/ testdata/

# Build Main Executable and Integration Test Executable
# the GOARCH has not a default value to allow the binary be built according to the host where the command
# was called. For example, if we call make docker-build in a local env which has the Apple Silicon M1 SO
# the docker BUILDPLATFORM arg will be linux/arm64 when for Apple x86 it will be linux/amd64. Therefore,
# by leaving it empty we can ensure that the container and binary shipped on it will have the same platform.
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
  CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH} \
  go build -trimpath -ldflags="-s -w" -o manager cmd/main.go && \
  CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH} \
  go test -c ./test/e2e

# Unit Test
FROM build AS test-results
ARG GOPROXY
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
  gofmt -d -e -s api cmd internal test/e2e && \
  go vet ./... && \
  go tool staticcheck ./... && \
  go tool errcheck -asserts -blank ./... && \
  go fix -diff ./... && \
  go test $(go list ./... | grep -v /e2e) -coverprofile cover.out

# Integration Test
FROM scratch AS integration-test
WORKDIR /test/e2e
COPY --from=build /workspace/e2e.test /test/e2e/e2e.test
COPY testdata/ /testdata/
USER 65532:65532
# Create /tmp, which the tests use for t.TempDir. This must be after USER, so
# that the directory is writable by the user
WORKDIR /tmp
WORKDIR /test/e2e

ENTRYPOINT ["/test/e2e/e2e.test"]

# Build the image for the manager
FROM scratch
# Add the CA certificates needed for the GitHub API
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /workspace/manager /manager
USER 65532:65532
# Create /tmp, which is used by the ArgoCD client for the gRPC-Web proxy socket
# This must be after USER, so that the directory is writable by the user
WORKDIR /tmp

ENTRYPOINT ["/manager"]
