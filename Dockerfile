# The UI is plain text, so it is built once on the build platform for every target.
FROM --platform=$BUILDPLATFORM node:24.22.3-slim AS web
WORKDIR /web
COPY web/package.json web/package-lock.json web/.npmrc ./
RUN npm ci --ignore-scripts
COPY web/index.html web/vite.config.ts web/svelte.config.js web/tsconfig.json ./
COPY web/src ./src
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1.26.12 AS build
ARG TARGETOS TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY web/*.go ./web/
COPY --from=web /web/dist ./web/dist
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -tags ui -trimpath -ldflags="-s -w" -o /out/gitlabanak ./cmd/gitlabanak \
 && mkdir /out/data

FROM scratch
COPY --from=build /out/gitlabanak /gitlabanak
# An empty /data owned by the runtime user, so a new volume mounted there is writable.
COPY --from=build --chown=65532:65532 /out/data /data
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/gitlabanak"]
