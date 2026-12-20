# Fair Play: one static binary with PocketBase, plus the built web app.
FROM node:24-alpine AS web
WORKDIR /src/apps/web
COPY apps/web/package.json apps/web/package-lock.json ./
RUN npm ci
COPY apps/web/ ./
RUN npm run build

FROM golang:1.27-alpine AS server
WORKDIR /src
COPY go.work ./
COPY apps/server/go.mod apps/server/go.sum apps/server/
RUN cd apps/server && go mod download
COPY apps/server/ apps/server/
RUN CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o /out/fairplay ./apps/server/cmd/fairplay \
    && mkdir -p /out/data/pb_data

FROM gcr.io/distroless/static-debian12:nonroot
WORKDIR /app
COPY --from=server /out/fairplay /app/fairplay
COPY --from=web /src/apps/web/dist /app/web
# A new volume takes this directory's owner, so the nonroot user can write it.
COPY --from=server --chown=65532:65532 /out/data /data
ENV JUKEBOX_HOST=0.0.0.0 \
    JUKEBOX_PORT=8787 \
    JUKEBOX_DATA=/data/pb_data \
    JUKEBOX_STATIC=/app/web
VOLUME /data
EXPOSE 8787
HEALTHCHECK --interval=30s --timeout=15s --start-period=20s \
  CMD ["/app/fairplay", "smoke", "--app", "http://127.0.0.1:8787"]
ENTRYPOINT ["/app/fairplay"]
