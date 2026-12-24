ARG BRCLIENTD_BASE=0.3.0
FROM ghcr.io/karamble/brclientd:${BRCLIENTD_BASE}
COPY supervisor.sh /supervisor.sh
COPY --chmod=755 healthcheck.sh /usr/local/bin/healthcheck
ENV HEALTHCHECK_STATE=/app-data/brclientd/control-state.json
ENTRYPOINT ["/bin/sh", "/supervisor.sh"]
