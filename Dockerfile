# syntax=docker/dockerfile:1
# Both programs cross-compile on the build machine, so a multi-arch build runs
# only the final stage's mkdir under emulation.
FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine AS build
ARG TARGETOS TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=dev
# Tailscale's own version goes in too: without it their list of machines says ERR-BuildInfo
RUN TS=$(go list -m -f '{{.Version}}' tailscale.com | sed 's/^v//') \
 && CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -tags tailscale,ts_omit_debug,ts_omit_peerapiserver -trimpath -ldflags "-s -w -X main.version=${VERSION} -X tailscale.com/version.longStamp=$TS -X tailscale.com/version.shortStamp=$TS" -o /out/netspline ./server \
 && cp "$(go list -m -f '{{.Dir}}' tailscale.com)/LICENSE" /out/tailscale-LICENSE

# netspline-tether, for Settings > Reach from anywhere: a static musl binary
FROM --platform=$BUILDPLATFORM rust:1-alpine AS tether
ARG TARGETARCH
RUN apk add --no-cache musl-dev zig \
 && cargo install --locked cargo-zigbuild@0.23.4
WORKDIR /src
COPY server/tether/Cargo.toml server/tether/Cargo.lock ./
COPY server/tether/src ./src
# a cache per architecture: the amd64 and arm64 builds run at once
RUN --mount=type=cache,target=/usr/local/cargo/registry,id=cargo-registry-$TARGETARCH \
    --mount=type=cache,target=/usr/local/cargo/git,id=cargo-git-$TARGETARCH \
    --mount=type=cache,target=/src/target,id=tether-$TARGETARCH \
    T=$([ "$TARGETARCH" = arm64 ] && echo aarch64 || echo x86_64)-unknown-linux-musl \
 && rustup target add $T \
 && cargo zigbuild --locked --release --target $T \
 && cp target/$T/release/netspline-tether /netspline-tether

FROM alpine:3.22
# burrow: the program's name until 0.1.4, for health checks and commands in people's files
RUN mkdir -p /data /drop /state && chmod 777 /drop /state && ln -s netspline /usr/local/bin/burrow
COPY --from=build /out/netspline /usr/local/bin/netspline
COPY --from=build /out/tailscale-LICENSE /usr/local/share/licenses/tailscale/LICENSE
COPY --from=tether /netspline-tether /usr/local/bin/netspline-tether
# No ENV: the ports and these folders are what the program takes anyway, and a NETSPLINE_ line
# here would come before a BURROW_ one that someone still has.
# 47823: the whole app, for your LAN. 47824: share links only, for your reverse proxy. Both HTTPS only.
EXPOSE 47823 47824
# not root by default; compose and the TrueNAS template set the files' owner instead
USER 65532:65532
HEALTHCHECK --interval=30s --timeout=5s CMD ["netspline", "healthcheck"]
ENTRYPOINT ["netspline"]
