FROM golang:1.27.5-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS build
WORKDIR /src
COPY go.mod go.sum ./
# A layer of their own, so changing the code doesn't download them again.
RUN go mod download
COPY *.go ./
# Without cgo the program needs no C library, so it runs in an empty image.
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /watcher .

FROM scratch
# HTTPS needs the certificates to check the watched site against.
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /watcher /watcher
USER 65532:65532
ENTRYPOINT ["/watcher"]
