# Use base golang image from Docker Hub
FROM golang:1.26-bookworm AS build
ENV GOWORK=off

# Install Node.js 24 from official image
COPY --from=node:24-bookworm /usr/local/bin /usr/local/bin
COPY --from=node:24-bookworm /usr/local/lib/node_modules /usr/local/lib/node_modules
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
    librsvg2-dev

# Install protoc-gen-go
RUN go install google.golang.org/protobuf/cmd/protoc-gen-go@latest
ENV PATH=$PATH:/go/bin

# Copy the application source code
WORKDIR /app
COPY . ./

# Install npm dependencies
WORKDIR /app/client
RUN npm ci && touch node_modules/.install-stamp

# Download Go module dependencies before build-proto-js resolves goutils
WORKDIR /app
RUN go -C server mod download && go -C scripts mod download

# Run build and checks from project root
WORKDIR /app
ARG ASSETS_URL=""
ARG ASSETS_BASE_URL=""
ARG API_BASE_URL=""
ARG ENVIRONMENT="dev"

RUN ASSET_URL="${ASSETS_URL:-$ASSETS_BASE_URL}" && \
    make build-proto && \
    make build-assets ASSETS_URL="${ASSET_URL}" API_BASE_URL="${API_BASE_URL}" && \
    make lint test

# Symlink /app/dist to client/public for automated static asset extraction
RUN ln -s /app/client/public /app/dist

# Prepare optional runtime configuration files if present in build context
RUN mkdir -p /app/config && \
    if [ -f /app/oidc-config.json ]; then cp /app/oidc-config.json /app/config/oidc-config.json; fi

# Compile the application statically to /app/server-bin
ARG SKAFFOLD_GO_GCFLAGS
ARG BACKEND=""
RUN echo "Go gcflags: ${SKAFFOLD_GO_GCFLAGS}, Backend build tag: ${BACKEND}"
WORKDIR /app/server
RUN CGO_ENABLED=0 go build -tags="${BACKEND}" -ldflags="-w -s" -gcflags="${SKAFFOLD_GO_GCFLAGS}" -mod=readonly -v -o /app/server-bin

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
