FROM node:24-alpine AS frontend
WORKDIR /src/web
COPY web/package.json web/pnpm-lock.yaml ./
RUN npm install -g pnpm@11.25.0 && pnpm install --frozen-lockfile --ignore-scripts
COPY web/ ./
RUN pnpm build

FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY web/assets.go ./web/
COPY --from=frontend /src/web/static ./web/static/
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /tracker ./cmd/tracker

FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /tracker /tracker
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/tracker"]
CMD ["serve", "--listen", ":8080"]
