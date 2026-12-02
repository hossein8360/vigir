# syntax=docker/dockerfile:1

FROM node:22-alpine AS web-builder
WORKDIR /src/web
COPY web/package.json web/package-lock.json* ./
RUN npm ci || npm install
COPY web/ ./
RUN npm run build

FROM golang:1.26-alpine AS go-builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web-builder /src/web/dist ./web/dist
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/vigir .

FROM gcr.io/distroless/static-debian12:nonroot
USER 65532:65532
WORKDIR /data
VOLUME ["/data"]
COPY --from=go-builder /out/vigir /usr/local/bin/vigir
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/vigir"]
CMD ["serve", "--data-dir", "/data", "--listen", ":8080"]
