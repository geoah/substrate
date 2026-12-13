# Build from this directory. The worker runs a locally pinned image ID.
FROM alpine:3.24
RUN apk add --no-cache xvfb xdotool at-spi2-core dbus py3-gobject3 galculator mousepad font-dejavu \
    && addgroup -g 65532 desktop \
    && adduser -D -u 65532 -G desktop -H -h /tmp desktop \
    && dbus-uuidgen --ensure=/etc/machine-id
COPY desktop.py /desktop.py
ENV DISPLAY=:1 HOME=/tmp XDG_RUNTIME_DIR=/tmp/runtime LC_ALL=C.UTF-8
USER 65532:65532
