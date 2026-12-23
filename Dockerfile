# Both build stages run on the builder's own architecture: the web app does not
# depend on it, and Go cross-compiles without emulation.
FROM --platform=$BUILDPLATFORM node:24-alpine@sha256:deb5d6677935319519001805859a80efb24b45a7e9e291f574809f3b938eba6f AS web
WORKDIR /src/web
RUN corepack enable
COPY web/package.json web/pnpm-lock.yaml web/pnpm-workspace.yaml ./
RUN pnpm install --frozen-lockfile
COPY web/ ./
RUN pnpm build

FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS server
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ cmd/
COPY internal/ internal/
COPY web/*.go web/
COPY --from=web /src/web/dist web/dist
# The tag of a release, which "plotgres version" prints without its "v".
ARG VERSION=development
ARG TARGETOS TARGETARCH
RUN --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -tags webapp -ldflags "-s -w -X main.version=${VERSION#v}" -o /plotgres ./cmd/plotgres

# The same program as an archive, for machines without Docker. Only
# scripts/build-programs.sh asks for these two stages, the image does not need them.
# The archive depends only on its contents and on the time in SOURCE_DATE_EPOCH.
FROM --platform=$BUILDPLATFORM debian:13-slim@sha256:faa19aad47c2bab02ff384beff2e98af8a452d6a089015a639b502e123d48979 AS pack
ARG TARGETOS TARGETARCH SOURCE_DATE_EPOCH
COPY --from=server /plotgres /pack/plotgres
COPY LICENSE cmd/plotgres/README.txt /pack/
RUN mkdir /archives && \
    chmod 755 /pack/plotgres && chmod 644 /pack/LICENSE /pack/README.txt && \
    tar --create --directory /pack --sort=name --format=ustar --owner=0 --group=0 --numeric-owner \
      --mtime="@$SOURCE_DATE_EPOCH" --transform="s,^,plotgres_${TARGETOS}_$TARGETARCH/," \
      LICENSE README.txt plotgres >/archive.tar && \
    gzip --no-name --best </archive.tar >"/archives/plotgres_${TARGETOS}_$TARGETARCH.tar.gz"

FROM scratch AS archive
COPY --from=pack /archives /

# Contains certificate authorities, time zones and an unprivileged user, but no shell.
FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
COPY LICENSE /LICENSE
COPY --from=server /plotgres /plotgres
EXPOSE 8080
HEALTHCHECK --interval=10s --timeout=5s --start-period=30s --start-interval=1s CMD ["/plotgres", "healthcheck"]
ENTRYPOINT ["/plotgres"]
