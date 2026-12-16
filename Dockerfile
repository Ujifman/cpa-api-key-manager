FROM golang:1.26-bookworm AS go-toolchain

FROM go-toolchain AS cpa-amd64
ADD --checksum=sha256:529cb737cb470f11e038ce58492cd8ec3ab6888b6e9724622e4e5c4797a6f060 https://github.com/router-for-me/CLIProxyAPI/releases/download/v8.1.28/CLIProxyAPI_8.1.28_linux_amd64.tar.gz /tmp/cpa.tar.gz

FROM go-toolchain AS cpa-arm64
ADD --checksum=sha256:cf528fe9d92a28deb75d30151b0770d774251c33562bf690e53cf47d09992639 https://github.com/router-for-me/CLIProxyAPI/releases/download/v8.1.28/CLIProxyAPI_8.1.28_linux_aarch64.tar.gz /tmp/cpa.tar.gz

FROM cpa-${TARGETARCH} AS cpa
RUN mkdir -p /out && tar -xzf /tmp/cpa.tar.gz -C /out cli-proxy-api

FROM quay.io/pypa/manylinux2014_x86_64@sha256:87d00d62fe5a878c2ac82a1b6dd025b930ff665db6204298eff11f5d13cd0c35 AS manylinux-amd64
FROM quay.io/pypa/manylinux2014_aarch64@sha256:3f24d3bca8d61e80cd0fe38806b5f437115066c743d535629ab5c8fa81c4092c AS manylinux-arm64

FROM manylinux-${TARGETARCH} AS build
COPY --from=go-toolchain /usr/local/go /usr/local/go
ENV GOPATH=/go
ENV PATH=/usr/local/go/bin:${PATH}
WORKDIR /build
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY src/ ./src/
ARG GO_TEST_RACE=true
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    go vet ./... && go test -race="$GO_TEST_RACE" ./...
SHELL ["/bin/bash", "-c"]
ARG RELEASE_VERSION=0.0.0-dev
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    if [ "$RELEASE_VERSION" != 0.0.0-dev ]; then \
        [[ "$RELEASE_VERSION" =~ ^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]] || exit 1; \
    fi && \
    mkdir -p /out && CGO_ENABLED=1 go build -trimpath -ldflags="-X main.pluginVersion=$RELEASE_VERSION" -buildmode=c-shared -o /out/cpa-api-key-manager.so ./src && \
    getconf GNU_LIBC_VERSION | grep -Fx 'glibc 2.17' && \
    max_glibc="$(readelf --version-info /out/cpa-api-key-manager.so | sed -n 's/.*Name: GLIBC_\([0-9.]*\).*/\1/p' | sort -V | tail -n 1)" && \
    test -n "$max_glibc" && printf 'Plugin requires glibc %s\n' "$max_glibc" && \
    test "$(printf '2.17\n%s\n' "$max_glibc" | sort -V | tail -n 1)" = 2.17

FROM build AS package
ARG TARGETARCH
ENV PATH=/opt/python/cp311-cp311/bin:$PATH
COPY LICENSE ABI-LICENSE README.md SECURITY.md CONTRIBUTING.md /out/package/
COPY --chmod=0755 install.sh /out/package/install.sh
COPY --from=go-toolchain /usr/share/common-licenses/Apache-2.0 /out/package/licenses/Apache-2.0.txt
COPY package_release.py ./
RUN --mount=type=cache,target=/go/pkg/mod \
    bash -n /out/package/install.sh && mkdir /out/release && \
    cp /out/cpa-api-key-manager.so /out/package/ && \
    cp /usr/local/go/LICENSE /out/package/licenses/go.txt && \
    yaml_dir="$(go list -m -f '{{.Dir}}' gopkg.in/yaml.v3)" && \
    cp "$yaml_dir/LICENSE" /out/package/licenses/yaml.txt && \
    cp "$yaml_dir/NOTICE" /out/package/licenses/yaml-notice.txt && \
    PACKAGE_DIR=/out/package OUTPUT_DIR=/out/release python3 package_release.py && \
    cd /out/release && sha256sum --check checksums.txt && \
    python3 -m zipfile -e *.zip /tmp/verify-package && \
    cmp /out/package/install.sh /tmp/verify-package/install.sh

FROM package AS integration
COPY --from=cpa /out/cli-proxy-api /usr/local/bin/CLIProxyAPI
COPY smoke.sh ./
RUN --network=none CPA_BIN=/usr/local/bin/CLIProxyAPI PLUGIN_LIB=/tmp/verify-package/cpa-api-key-manager.so bash smoke.sh

FROM scratch AS artifact
COPY --from=integration /out/cpa-api-key-manager.so /cpa-api-key-manager.so

FROM scratch AS release
COPY --from=integration /out/release/ /
