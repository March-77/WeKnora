FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
COPY third_party/anydoc-go ./third_party/anydoc-go
COPY api ./api
COPY sdk ./sdk
COPY internal/extension/testdata/malicious-plugin ./internal/extension/testdata/malicious-plugin
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/plugin ./internal/extension/testdata/malicious-plugin

FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /out/plugin /plugin
USER 65532:65532
ENTRYPOINT ["/plugin"]
