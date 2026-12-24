FROM --platform=$BUILDPLATFORM node:24.22.3-bookworm AS web
WORKDIR /src/web
COPY web/package*.json ./
RUN npm ci
COPY locales/ /src/locales/
COPY web/ ./
# CI type-checks the web app; the image needs only the Vite bundle (web/test imports files outside web/).
RUN npm exec -- vite build && node scripts/licenses.mjs > /licenses-web.txt

FROM --platform=$BUILDPLATFORM golang:1.26.12-bookworm@sha256:3b99e9aac875be108f84977411858dff8155b1ee26f154a4c025139f7b3353ff AS build
ARG TARGETOS
ARG TARGETARCH
ARG VERSION=dev
ARG COMMIT=unknown
ARG DATE=unknown
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -buildvcs=false \
    -ldflags "-s -w -buildid= -X salescompel/internal/buildinfo.Version=$VERSION -X salescompel/internal/buildinfo.Commit=$COMMIT -X salescompel/internal/buildinfo.Date=$DATE" \
    -o /out/salescompel ./cmd/salescompel \
    && GOOS=$TARGETOS GOARCH=$TARGETARCH scripts/go-licenses.sh > /out/licenses-go.txt

FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
ARG VERSION=dev
LABEL org.opencontainers.image.title="SalesCompel" \
      org.opencontainers.image.description="Open-source Salesforce-compatible platform" \
      org.opencontainers.image.source="https://github.com/occupysaas/salescompel" \
      org.opencontainers.image.documentation="https://github.com/occupysaas/salescompel/blob/main/README.md" \
      org.opencontainers.image.licenses="Apache-2.0" \
      org.opencontainers.image.version="${VERSION}"
COPY --from=build /out/salescompel /salescompel
COPY --from=web /src/web/dist /usr/share/salescompel/web
COPY LICENSE NOTICE THIRD_PARTY_NOTICES.md /usr/share/doc/salescompel/
COPY --from=build /out/licenses-go.txt /usr/share/doc/salescompel/licenses/go.txt
COPY --from=web /licenses-web.txt /usr/share/doc/salescompel/licenses/web.txt
EXPOSE 8443
ENTRYPOINT ["/salescompel"]
# Operators must replace CMD and add --public-url (no sensible default); see .github/release-docker.md.
CMD ["serve","--addr",":8443","--tls-cert","/etc/salescompel/tls/tls.crt","--tls-key","/etc/salescompel/tls/tls.key","--assets","/usr/share/salescompel/web"]
