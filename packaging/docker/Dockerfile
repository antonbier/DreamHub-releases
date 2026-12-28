# DreamHub as a container (Unraid and other Docker hosts); docs/PLAN_UNRAID.md.
# Not built from source here: packaging/build-image.sh cross-compiles the
# binary (with the web UI embedded) into the build context first, so the image
# holds only the program and certificates. No ffmpeg on purpose: it only serves
# ad detection and lossless cutting, which work on recordings on the same
# machine — a container has none (the box's recordings are remote) — and it
# would add about 500 MB.
FROM debian:bookworm-slim

RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates tzdata curl \
 && rm -rf /var/lib/apt/lists/* \
 # 99:100 is Unraid's nobody:users; /config is everything DreamHub keeps
 # (database, keys, the certificate authority).
 && mkdir -p /config && chown 99:100 /config

COPY --chmod=0755 dreamhub /usr/bin/dreamhub
# The license and the notices of the libraries inside (GPL: a copy with every binary).
COPY --chmod=0644 legal/ /usr/share/doc/dreamhub/

ENV DREAMHUB_MODE=live \
    DREAMHUB_FLAVOR=docker \
    DREAMHUB_DATA_DIR=/config \
    DREAMHUB_LISTEN_ADDR=:8765

# Web, HTTPS (own certificate authority; DREAMHUB_TLS_ADDR=off turns it off)
# and the tuner on its own port (only used when a feed turns it on).
EXPOSE 8765 8766 8767
VOLUME /config
USER 99:100

HEALTHCHECK --interval=30s --timeout=5s --start-period=20s --retries=3 \
  CMD curl -fsS http://127.0.0.1:8765/api/v1/health >/dev/null || exit 1

ENTRYPOINT ["/usr/bin/dreamhub"]
