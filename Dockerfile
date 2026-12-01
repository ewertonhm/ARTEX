# syntax=docker/dockerfile:1
#
# Imagem local endurecida (não use autumn27/artex).
# - Base pinada por digest (conteúdo fixo, não só a tag)
# - Node a partir do tarball oficial + sha256sum (sem curl|bash / NodeSource)
# - Playwright com versões travadas (sem @latest)
#
# Pré-requisito: ./docker-build.ps1 ou ./docker-build.sh
#   (frontend → server/webui/dist → binário Linux → baixa Node → docker build)
FROM python@sha256:44cf1793efa7c7a476bb0f2cff81443f4a072c90c1cb127e2924933daa3e8c64
ARG TARGETARCH

# Ferramentas de recon + xz para extrair o tarball do Node.
RUN apt-get update && apt-get install -y --no-install-recommends \
      ca-certificates ripgrep curl wget vim git jq unzip xz-utils \
      dnsutils iputils-ping netcat-openbsd inetutils-telnet whois nmap \
    && rm -rf /var/lib/apt/lists/*

# Node.js oficial: o build script coloca o tarball em docker/deps/node/
# (NÃO use a pasta vendor/ — o Go trata vendor/ como módulos vendored.)
# Hashes de https://nodejs.org/dist/v22.22.0/SHASUMS256.txt
ARG NODE_VERSION=22.22.0
COPY docker/deps/node/ /tmp/node-dist/
RUN set -eux; \
    case "${TARGETARCH}" in \
      amd64) NODE_ARCH=x64;   NODE_SHA256=9aa8e9d2298ab68c600bd6fb86a6c13bce11a4eca1ba9b39d79fa021755d7c37 ;; \
      arm64) NODE_ARCH=arm64; NODE_SHA256=1bf1eb9ee63ffc4e5d324c0b9b62cf4a289f44332dfef9607cea1a0d9596ba6f ;; \
      *) echo "TARGETARCH não suportado: ${TARGETARCH}"; exit 1 ;; \
    esac; \
    TAR="/tmp/node-dist/node-v${NODE_VERSION}-linux-${NODE_ARCH}.tar.xz"; \
    test -f "${TAR}"; \
    echo "${NODE_SHA256}  ${TAR}" | sha256sum -c -; \
    tar -xJf "${TAR}" -C /usr/local --strip-components=1; \
    rm -rf /tmp/node-dist; \
    node -v; npm -v

# Playwright pinado (sem @latest). Chromium ainda vem do CDN oficial na build.
RUN npm install -g @playwright/mcp@0.0.86 @playwright/cli@0.1.25 playwright@1.65.1 \
    && playwright-cli --help \
    && playwright install --with-deps chromium \
    && rm -rf /var/lib/apt/lists/*

WORKDIR /app
# Binário Linux pré-compilado (dist/amd64/artex ou dist/arm64/artex)
COPY dist/${TARGETARCH}/artex /app/artex
COPY start.sh /app/start.sh
RUN chmod +x /app/artex /app/start.sh
COPY skills/ /app/skills/
VOLUME ["/app/data"]
EXPOSE 8787 8788
ENTRYPOINT ["/app/start.sh"]
CMD ["-addr", ":8787", "-proxy", ":8788"]
