# Build context contains a static guest binary and an operator-pinned bare
# clone called source. No credentials, user Git configuration or hooks.
FROM golang:1.27.5-alpine@sha256:116c17d8c68fa18fe4d06e6701246279c4640780f2b45d91282fa33b3bc8e3b1
RUN apk add --no-cache git
COPY guest /usr/local/bin/guest
COPY source/ /source/
ENTRYPOINT ["/usr/local/bin/guest"]
