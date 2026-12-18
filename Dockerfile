# Pinned build image (Go and Alpine versions): bump it together with go.mod.
# The web interface is already built in web/dist, which the binary embeds.
FROM golang:1.27.5-alpine3.24 AS build
ARG VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X koncierge/internal/buildinfo.Version=${VERSION}" -o /koncierge ./cmd/koncierge
RUN mkdir -p /out/var/lib/koncierge

# No default configuration: mount yours on /etc/koncierge/koncierge.yaml, with
# server.listen on 0.0.0.0. The relative data_dir of the example ends up in the
# volume.
FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /koncierge /koncierge
COPY --from=build --chown=65532:65532 /out/var/lib/koncierge /var/lib/koncierge
USER 65532:65532
WORKDIR /var/lib/koncierge
VOLUME ["/var/lib/koncierge"]
EXPOSE 8090
# No shell nor curl in the image: the binary probes its own /healthz.
HEALTHCHECK --interval=10s --timeout=5s --start-period=20s --retries=3 CMD ["/koncierge","healthcheck","-config","/etc/koncierge/koncierge.yaml"]
ENTRYPOINT ["/koncierge"]
CMD ["serve", "-config", "/etc/koncierge/koncierge.yaml"]
