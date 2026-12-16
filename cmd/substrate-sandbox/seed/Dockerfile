# Use a reviewed tools image with Git, /bin/sh and /usr/bin/timeout.
# Only the last layers change with the project. No host checkout is mounted.
ARG TOOLS_IMAGE=scratch
FROM ${TOOLS_IMAGE}
USER 65532:65532
WORKDIR /opt/substrate-source
COPY --chown=65532:65532 objects.git/ .git/
COPY --chmod=0444 revision /opt/substrate-revision
RUN test "$(git rev-parse HEAD)" = "$(cat /opt/substrate-revision)" && \
    GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_GLOBAL=/dev/null git -c core.hooksPath=/dev/null reset --hard HEAD
