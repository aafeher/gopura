# The image of the portal. The context is the top of the checkout: docker build --file deploy/portal/Dockerfile .
FROM jdxcode/mise:2026.12.19@sha256:8e23abcdcdf40603b71e82b49dd31b6f139e5a62b8fb669cfda07e4a121693f1 AS mise

FROM buildpack-deps:trixie-scm@sha256:89616a31658cb4824ce7265ae639c9240d91662ac28a88538e644b5ae277e02f AS build
# Node.js needs it. Nothing of this stage except the program gets into the image.
RUN apt-get update && apt-get install --yes --no-install-recommends libatomic1
COPY --from=mise /usr/local/bin/mise /usr/local/bin/mise
WORKDIR /src
ENV MISE_TRUSTED_CONFIG_PATHS=/src MISE_TASK_RUN_AUTO_INSTALL=false
COPY mise.toml mise.lock ./
# The versions and checksums of the development environment.
RUN mise install go node pnpm
COPY go.mod go.sum ./
RUN mise exec go -- go mod download
COPY web/package.json web/pnpm-lock.yaml web/pnpm-workspace.yaml web/
RUN mise run deps
# With .git, because Go takes the version of the program from there.
COPY . .
RUN --mount=type=cache,target=/root/.cache/go-build mise run build

# No shell, no package manager. It contains certificate authorities and time zones.
FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
COPY --from=build /src/bin/gopura /usr/local/bin/gopura
# Health checks stay on 127.0.0.1, so that no other container reaches them.
ENV GOPURA_LISTEN=:8080
USER 65532:65532
EXPOSE 8080
# It is healthy when people can sign in, so the first start takes as long as the one of the sign-in engine.
HEALTHCHECK --interval=10s --timeout=5s --start-period=240s --start-interval=1s CMD ["/usr/local/bin/gopura", "health"]
ENTRYPOINT ["/usr/local/bin/gopura"]
CMD ["serve"]
