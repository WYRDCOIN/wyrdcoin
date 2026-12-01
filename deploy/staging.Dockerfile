# Runtime images for an already-built Linux amd64 node and backend.
FROM debian:trixie-slim AS node
RUN apt-get update \
    && apt-get install -y --no-install-recommends libbz2-1.0 liblzma5 libzstd1 zlib1g \
    && rm -rf /var/lib/apt/lists/*
COPY bin/nano_node /usr/local/bin/nano_node
ENV HOME=/var/lib/wyrdcoin-node/data
USER 10001:10001
ENTRYPOINT ["/usr/local/bin/nano_node"]

FROM debian:trixie-slim AS backend
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates \
    && rm -rf /var/lib/apt/lists/*
COPY bin/wyrdcoin-backend /usr/local/bin/wyrdcoin-backend
USER 10002:10002
ENTRYPOINT ["/usr/local/bin/wyrdcoin-backend"]

FROM nginx:stable-alpine AS web
WORKDIR /opt/wyrdcoin
COPY nginx-staging.conf ./nginx.conf
COPY frontend/public/ ./frontend/public/
USER nginx
ENTRYPOINT ["nginx", "-p", "/opt/wyrdcoin/", "-c", "nginx.conf", "-g", "daemon off;"]
