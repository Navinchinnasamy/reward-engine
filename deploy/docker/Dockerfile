# API image. The dashboard is built and embedded, so this one image can serve
# both; set RE_SERVE_UI=false when the Nginx image serves the dashboard.
# Build from the repo root:  docker build -f deploy/docker/Dockerfile -t reward-engine:1.0.0 .

FROM node:22-alpine AS ui
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
RUN npm run build

FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=ui /src/web/dist ./internal/web/dist
ARG VERSION=1.0.0
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X rewardengine/internal/app.Version=${VERSION}" \
      -o /out/rewardengine ./cmd/rewardengine \
 && CGO_ENABLED=0 go build -trimpath -o /out/loadtest ./cmd/loadtest

# Distroless: no shell, no package manager, runs as a non-root user.
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/rewardengine /usr/local/bin/rewardengine
COPY --from=build /out/loadtest /usr/local/bin/loadtest
ENV RE_MODE=full RE_SERVER_ADDR=:8080 RE_LOG_FORMAT=json
EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/usr/local/bin/rewardengine"]
CMD ["serve"]
