# Stage 1: Build the frontend
FROM node:20 AS build-client
WORKDIR /app/client
COPY client/package*.json ./
# If package-lock isn't generated yet it's fine, it will fall back correctly
RUN npm install
COPY client/ ./
RUN npm run build

# Stage 2: Build the backend
FROM golang:1.22-bookworm AS build-server
WORKDIR /app
COPY go.mod go.sum* ./
RUN go mod download
COPY . ./
# Copy client assets from the other stage so we can version them
COPY --from=build-client /app/client/public ./client/public
RUN go run scripts/version_assets.go
RUN go build -mod=readonly -v -o /server

# Stage 3: Separate deployment image
FROM ubuntu:noble
RUN apt-get -q update && apt-get -q install -y ca-certificates && update-ca-certificates

WORKDIR /app
COPY --from=build-server /server ./server
COPY --from=build-server /app/client/public ./client/public

ENV PORT=8080
EXPOSE 8080

ENTRYPOINT ["./server"]
