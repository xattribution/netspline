# syntax=docker/dockerfile:1
# Build from the repository's root:
#   docker build -f deploy/connect/Dockerfile -t netspline-connect .
FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine AS build
ARG TARGETOS TARGETARCH
RUN apk add --no-cache ca-certificates
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY internal ./internal
COPY cmd/netspline-connect ./cmd/netspline-connect
ARG VERSION=dev
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/bin/netspline-connect ./cmd/netspline-connect \
 && ln -s netspline-connect /out/bin/burrow-connect \
 && mkdir -p /out/data # the link: its name until 0.1.4, for commands in people's notes and scripts

# the programs for people who send files, which the page behind a code offers
FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine AS programs
WORKDIR /src
COPY go.mod go.sum ./
COPY desktop/go.mod desktop/go.sum ./desktop/
RUN go mod download && cd desktop && go mod download
COPY internal ./internal
COPY cmd/netspline-send ./cmd/netspline-send
COPY desktop ./desktop
ARG VERSION=dev
RUN sh desktop/package/send.sh "$VERSION" && rm dist/send/*terminal.exe

# one static program and the public certificate authorities, no shell
FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /out/bin/ /
# a new named volume takes this folder's owner
COPY --from=build --chown=65532:65532 --chmod=700 /out/data /data
COPY --from=programs --chmod=755 /src/dist/send /programs
# With the name from before, so that both this line and one with today's name in .env come first
ENV BURROW_CONNECT_PROGRAMS=/programs
USER 65532:65532
# HTTPS and share hostnames. Publish it as port 443
EXPOSE 47833
# STUN, for direct connections
EXPOSE 3478/udp
VOLUME /data
HEALTHCHECK --interval=30s --timeout=5s --start-period=5s CMD ["/netspline-connect", "healthcheck"]
ENTRYPOINT ["/netspline-connect"]
