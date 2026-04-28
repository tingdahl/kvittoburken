# Stage 1: Build the frontend
FROM node:20 AS build-client
WORKDIR /app
# Copy everything so we can access protos in parent directories
COPY . .
WORKDIR /app/client
RUN npm install
RUN npm run build-proto
RUN npm run build

# Stage 2: Build the backend
FROM golang:1.22-bookworm AS build-server
# Install protoc
RUN apt-get update && apt-get install -y protobuf-compiler
# Install protoc-gen-go
RUN go install google.golang.org/protobuf/cmd/protoc-gen-go@latest
# Ensure go/bin is in PATH
ENV PATH=$PATH:/go/bin

WORKDIR /app
COPY server/go.mod server/go.sum* ./server/
RUN cd server && go mod download
COPY . ./

# Run protobuf generation for Go
RUN make build-proto-go

# Copy client assets from the other stage so we can version them
COPY --from=build-client /app/client/public ./client/public
RUN go run scripts/version_assets.go
RUN cd server && go build -mod=readonly -v -o /server

# Stage 3: Separate deployment image
FROM ubuntu:noble
RUN apt-get -q update && apt-get -q install -y ca-certificates && update-ca-certificates

WORKDIR /app
COPY --from=build-server /server ./server
COPY --from=build-server /app/client/public ./client/public

ENV PORT=8080
EXPOSE 8080

ENTRYPOINT ["./server"]
