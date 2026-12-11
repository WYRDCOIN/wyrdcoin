# Runtime images for an already-built Linux amd64 node and backend.
FROM debian:trixie-slim AS node
RUN apt-get update \
    && apt-get install -y --no-install-recommends libbz2-1.0 liblzma5 libzstd1 zlib1g \
    && rm -rf /var/lib/apt/lists/* \
    && mkdir -p /var/lib/wyrdcoin-node/data \
    && chown -R 10001:10001 /var/lib/wyrdcoin-node
COPY bin/nano_node /usr/local/bin/nano_node
ENV HOME=/var/lib/wyrdcoin-node/data
USER 10001:10001
ENTRYPOINT ["/usr/local/bin/nano_node"]

FROM debian:trixie-slim AS wallet
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates nginx supervisor \
    && rm -rf /var/lib/apt/lists/* \
    && mkdir -p /var/lib/wyrdcoin-wallet/data \
        /opt/wyrdcoin/logs \
        /tmp/wyrdcoin-nginx-client_body \
        /tmp/wyrdcoin-nginx-proxy \
        /tmp/wyrdcoin-nginx-fastcgi \
        /tmp/wyrdcoin-nginx-uwsgi \
        /tmp/wyrdcoin-nginx-scgi \
    && chown -R 10002:10002 /var/lib/wyrdcoin-wallet /opt/wyrdcoin/logs /tmp/wyrdcoin-nginx-*
WORKDIR /opt/wyrdcoin
COPY nginx-staging.conf ./nginx.conf
COPY frontend/public/ ./frontend/public/
COPY bin/wyrdcoin-backend /usr/local/bin/wyrdcoin-backend
COPY supervisord.conf /etc/supervisord.conf
COPY bin/wallet-entrypoint /usr/local/bin/wallet-entrypoint
# The nginx worker runs as 10002 and must be able to read the frontend
# assets regardless of the permissions they had in the build context.
RUN chmod -R a+rX /opt/wyrdcoin/frontend \
    && chmod 0755 /usr/local/bin/wallet-entrypoint
USER 10002:10002
ENTRYPOINT ["/usr/local/bin/wallet-entrypoint"]

# Discord gateway bot: no writable state or credentials are baked into the image.
FROM debian:trixie-slim AS discord
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates \
    && rm -rf /var/lib/apt/lists/* \
    && useradd --system --uid 10003 --no-create-home --shell /usr/sbin/nologin wyrdcoin
COPY --chown=10003:10003 bin/wyrdcoin-discord /usr/local/bin/wyrdcoin-discord
USER 10003:10003
ENTRYPOINT ["/usr/local/bin/wyrdcoin-discord"]
