FROM golang:1.26-alpine AS build
WORKDIR /src
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/weknora-plugin-github ./cmd/weknora-plugin-github

FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /out/weknora-plugin-github /weknora-plugin-github
USER 65532:65532
ENTRYPOINT ["/weknora-plugin-github"]
