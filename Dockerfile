# Both build stages run on the builder's own architecture: the web app does not
# depend on it, and Go cross-compiles without emulation.
FROM --platform=$BUILDPLATFORM node:24-alpine@sha256:deb5d6677935319519001805859a80efb24b45a7e9e291f574809f3b938eba6f AS web
WORKDIR /src/web
RUN corepack enable
COPY web/package.json web/pnpm-lock.yaml web/pnpm-workspace.yaml ./
RUN pnpm install --frozen-lockfile
COPY web/ ./
RUN pnpm build # Also writes /src/bin/web-licences.txt.

# The web app that the server below contains, with its licences, for the Go package: see scripts/go-package.sh.
FROM scratch AS web-app
COPY --from=web /src/web/dist /dist
COPY --from=web /src/bin/web-licences.txt /

FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS sources
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ cmd/
COPY internal/ internal/
COPY web/*.go web/
COPY web/src/charts/embed.go web/src/charts/countries.json web/src/charts/countryNames.json web/src/charts/
COPY --from=web /src/web/dist web/dist

FROM sources AS server
# The tag of a release, which "plotgres version" prints without its "v".
ARG VERSION=development
ARG TARGETOS TARGETARCH
RUN --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -tags webapp -ldflags "-s -w -X main.version=${VERSION#v}" -o /plotgres ./cmd/plotgres

# The licences of what is in the program, which has to come with every copy of it.
COPY scripts/go-licences.sh scripts/
COPY --from=web /src/bin/web-licences.txt /web-licences.txt
RUN { printf 'Plotgres contains the software below, under these licences. That of Plotgres is in the file LICENSE.\n\n' && \
      CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH scripts/go-licences.sh -tags webapp ./cmd/plotgres && \
      echo && cat /web-licences.txt; \
    } >/THIRD-PARTY-LICENSES.txt

# The same program as an archive, for machines without Docker. Only
# scripts/build-programs.sh asks for these two stages, the image does not need them.
# The archive depends only on its contents and on the time in SOURCE_DATE_EPOCH.
FROM --platform=$BUILDPLATFORM debian:13-slim@sha256:faa19aad47c2bab02ff384beff2e98af8a452d6a089015a639b502e123d48979 AS pack
ARG TARGETOS TARGETARCH SOURCE_DATE_EPOCH
COPY --from=server /plotgres /THIRD-PARTY-LICENSES.txt /pack/
COPY LICENSE cmd/plotgres/README.txt /pack/
RUN mkdir /archives && \
    chmod 755 /pack/plotgres && chmod 644 /pack/*.txt /pack/LICENSE && \
    tar --create --directory /pack --sort=name --format=ustar --owner=0 --group=0 --numeric-owner \
      --mtime="@$SOURCE_DATE_EPOCH" --transform="s,^,plotgres_${TARGETOS}_$TARGETARCH/," \
      LICENSE README.txt THIRD-PARTY-LICENSES.txt plotgres >/archive.tar && \
    gzip --no-name --best </archive.tar >"/archives/plotgres_${TARGETOS}_$TARGETARCH.tar.gz"

FROM scratch AS archive
COPY --from=pack /archives /

# The npm packages, with which Plotgres runs in a Node process: see docs/node.md. Only scripts/build-packages.sh asks for
# these stages, the image does not need them. It passes the archives from above as "programs", so the packages have the
# same programs as a release.
FROM scratch AS programs

FROM sources AS node-server
COPY scripts/build-node-server.sh scripts/go-licences.sh scripts/
COPY --from=web /src/bin/web-licences.txt bin/
ARG VERSION=development
RUN --mount=type=cache,target=/root/.cache/go-build scripts/build-node-server.sh "${VERSION#v}" /server

FROM web AS node-packages
WORKDIR /src/node
COPY node/ ./
RUN pnpm install --frozen-lockfile
COPY LICENSE ../LICENSE
COPY --from=node-server /server /server
COPY --from=programs / /programs/
ARG VERSION=development
ARG COMMIT=""
# How tightly the WebAssembly is compressed, see pack.ts.
ARG QUALITY=11
RUN pnpm build && node scripts/pack.ts "${VERSION#v}" /server /programs /packages

FROM scratch AS packages
COPY --from=node-packages /packages /

# Contains certificate authorities, time zones and an unprivileged user, but no shell.
FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
COPY LICENSE /LICENSE
COPY --from=server /plotgres /THIRD-PARTY-LICENSES.txt /
EXPOSE 8080
HEALTHCHECK --interval=10s --timeout=5s --start-period=30s --start-interval=1s CMD ["/plotgres", "healthcheck"]
ENTRYPOINT ["/plotgres"]
