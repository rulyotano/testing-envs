# One image: the Go API, which also serves the built web app on the same port.
# Build from the repository root: docker build -t testing-envs .

FROM node:22-alpine AS web
WORKDIR /web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
# Optional link to Argo CD on each environment's page, fixed at build time.
ARG VITE_ARGOCD_URL=""
ENV VITE_ARGOCD_URL=$VITE_ARGOCD_URL
RUN npm run build

FROM golang:1.26-alpine AS api
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /api ./cmd/api

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=api /api /api
COPY --from=web /web/dist /web
ENV LISTEN_ADDR=:8080 WEB_DIR=/web
EXPOSE 8080
ENTRYPOINT ["/api"]
