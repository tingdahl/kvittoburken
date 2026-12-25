# Use host-architecture Node image and golang image so multi-arch builds run natively without QEMU
FROM --platform=$BUILDPLATFORM node:26-bookworm AS node
FROM --platform=$BUILDPLATFORM golang:1.27-bookworm AS build
ENV GOWORK=off

# Install Node.js 24 from official image (host architecture)
COPY --from=node /usr/local/bin /usr/local/bin
COPY --from=node /usr/local/lib/node_modules /usr/local/lib/node_modules
RUN apt-get -q update && apt-get -q install -y \
    protobuf-compiler \
    bash \
    ca-certificates \
    build-essential \
    pkg-config \
    libcairo2-dev \
    libpango1.0-dev \
    libjpeg-dev \
    libgif-dev \
    librsvg2-dev && \
    rm -rf /var/lib/apt/lists/*

# Install protoc-gen-go
RUN go install google.golang.org/protobuf/cmd/protoc-gen-go@latest
ENV PATH=$PATH:/go/bin

# Install npm dependencies (cached when package*.json is unchanged)
WORKDIR /app/client
COPY client/package.json client/package-lock.json ./
RUN npm ci && touch node_modules/.install-stamp

# Download Go module dependencies (cached when go.mod/go.sum are unchanged)
WORKDIR /app
COPY server/go.mod server/go.sum ./server/
COPY scripts/go.mod scripts/go.sum ./scripts/
RUN go -C server mod download && go -C scripts mod download

# Copy the application source code
COPY . ./

# Run build and checks from project root
WORKDIR /app
ARG ASSETS_URL=""
ARG ASSETS_BASE_URL=""
ARG API_URL=""
ARG ENVIRONMENT="dev"

RUN touch /app/client/node_modules/.install-stamp && \
    ASSET_URL="${ASSETS_URL:-$ASSETS_BASE_URL}" && \
    make build-proto && \
    make build-assets ASSETS_URL="${ASSET_URL}" API_URL="${API_URL}" && \
    make lint test

# Symlink /app/dist to client/public for automated static asset extraction
RUN ln -s /app/client/public /app/dist

# Prepare optional runtime configuration files if present in build context
RUN mkdir -p /app/config && \
    if [ -f /app/oidc-config.json ]; then cp /app/oidc-config.json /app/config/oidc-config.json; fi

# Compile the application statically to /app/server-bin for the target architecture
ARG TARGETOS
ARG TARGETARCH
ARG SKAFFOLD_GO_GCFLAGS
ARG BACKEND=""
ARG EMAIL_PROVIDER="smtp"
RUN echo "Target: ${TARGETOS}/${TARGETARCH}, Go gcflags: ${SKAFFOLD_GO_GCFLAGS}, Backend build tag: ${BACKEND}, Email provider: ${EMAIL_PROVIDER}"
WORKDIR /app/server
RUN TAGS="${BACKEND}"; \
    if [ "${ENVIRONMENT}" = "test" ]; then \
        if [ -n "${TAGS}" ]; then TAGS="${TAGS},testendpoints"; else TAGS="testendpoints"; fi; \
    fi; \
    case "${EMAIL_PROVIDER}" in \
        smtp) TAGS="${TAGS:+${TAGS},}exclude_noop" ;; \
        noop) TAGS="${TAGS:+${TAGS},}exclude_smtp" ;; \
        *) echo "Unknown EMAIL_PROVIDER: ${EMAIL_PROVIDER} (expected smtp or noop)" >&2; exit 1 ;; \
    esac; \
    echo "Compile tags: ${TAGS}"; \
    CGO_ENABLED=0 GOOS="${TARGETOS}" GOARCH="${TARGETARCH}" go build -tags="${TAGS}" -ldflags="-w -s" -gcflags="${SKAFFOLD_GO_GCFLAGS}" -mod=readonly -v -o /app/server-bin

# Create minimal deployment image from empty container
FROM scratch

# Copy root CA certificates for HTTPS/TLS requests
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/

# Copy application binary, static assets, and optional configuration
WORKDIR /app
COPY --from=build /app/server-bin ./server
COPY --from=build /app/client/public client/public
COPY --from=build /app/config/ ./

# Run as non-root (nobody:nogroup)
USER 65534:65534

ENV PORT=80
EXPOSE 80 8080

ENTRYPOINT ["./server"]
