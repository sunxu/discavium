# Ubuntu 官方 linux/amd64 manifest，工具版本与 v0.6.0 冷 L4 对齐。
FROM ubuntu:24.04@sha256:b7521181b30c566b297c6b60a0a59124213353c05552c67c76285ffef2866486
SHELL ["/bin/bash", "-o", "pipefail", "-c"]
ENV DEBIAN_FRONTEND=noninteractive
ENV CGO_ENABLED=0 GOTOOLCHAIN=local PLAYWRIGHT_BROWSERS_PATH=/opt/discavium-browsers NODE_PATH=/opt/discavium-browser/node_modules
ENV PATH=/usr/local/go/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin
RUN apt-get update && apt-get install -y --no-install-recommends bash ca-certificates curl git python3 xz-utils tar unzip zip zstd flac=1.4.3+ds-2.1ubuntu2 && rm -rf /var/lib/apt/lists/*
RUN set -eux; cd /tmp; curl -fSL --retry 3 -o go.tar.gz https://go.dev/dl/go1.26.12.linux-amd64.tar.gz; \
    echo '625e6b3f7170876645a980a9c5813c1bba8b3182ba2d06f002b8dcbb599b9f1f  go.tar.gz' | sha256sum -c -; \
    tar -C /usr/local -xzf go.tar.gz; rm go.tar.gz; \
    curl -fSL --retry 3 -o node.tar.xz https://nodejs.org/dist/v22.23.5/node-v22.23.5-linux-x64.tar.xz; \
    echo 'cdeb8670a0c81f51b4dc4ac61919f9b1ad917b304bf8221eb939570663d240f8  node.tar.xz' | sha256sum -c -; \
    tar -C /usr/local --strip-components=1 -xJf node.tar.xz; rm node.tar.xz
COPY package.json package-lock.json /opt/discavium-browser/
RUN set -eux; cd /opt/discavium-browser; npm ci --omit=optional --no-audit --no-fund; \
    ./node_modules/.bin/playwright install --with-deps chromium; \
    rm -rf /var/lib/apt/lists/* /root/.npm; \
    chmod -R a+rX /opt/discavium-browser /opt/discavium-browsers
COPY smoke.sh /usr/local/bin/discavium-ci-smoke
RUN chmod 755 /usr/local/bin/discavium-ci-smoke && discavium-ci-smoke
LABEL org.opencontainers.image.source="https://github.com/sunxu/discavium"
