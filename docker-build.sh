#!/usr/bin/env bash
# Build local da imagem ARTEX endurecida (sem autumn27/artex).
# Pipeline: frontend → server/webui/dist → binário Linux → Node tarball (sha256) → docker build
#
# Uso:
#   ./docker-build.sh
#   ARTEX_TAG=v0.3.3 ./docker-build.sh
#   ./docker-build.sh --skip-npm-ci
set -euo pipefail
cd "$(cd "$(dirname "$0")" && pwd)"

info(){ printf '\033[36m[*]\033[0m %s\n' "$*"; }
ok(){   printf '\033[32m[+]\033[0m %s\n' "$*"; }
die(){  printf '\033[31m[x]\033[0m %s\n' "$*" >&2; exit 1; }

SKIP_NPM_CI=0
TAG="${ARTEX_TAG:-latest}"
ARCH="${ARTEX_DOCKER_ARCH:-amd64}"
NODE_VERSION="22.22.0"

while [ "$#" -gt 0 ]; do
  case "$1" in
    --skip-npm-ci) SKIP_NPM_CI=1; shift ;;
    --tag) TAG="$2"; shift 2 ;;
    --arch) ARCH="$2"; shift 2 ;;
    *) die "opção desconhecida: $1" ;;
  esac
done

# https://nodejs.org/dist/v22.22.0/SHASUMS256.txt
case "$ARCH" in
  amd64) NODE_ARCH=x64;   NODE_SHA256=9aa8e9d2298ab68c600bd6fb86a6c13bce11a4eca1ba9b39d79fa021755d7c37 ;;
  arm64) NODE_ARCH=arm64; NODE_SHA256=1bf1eb9ee63ffc4e5d324c0b9b62cf4a289f44332dfef9607cea1a0d9596ba6f ;;
  *) die "arch não suportada: $ARCH (use amd64 ou arm64)" ;;
esac

command -v npm >/dev/null 2>&1 || die "npm não encontrado"
command -v go >/dev/null 2>&1 || die "go não encontrado"
command -v docker >/dev/null 2>&1 || die "docker não encontrado"
command -v curl >/dev/null 2>&1 || die "curl não encontrado"
command -v sha256sum >/dev/null 2>&1 || die "sha256sum não encontrado"

info "Go: $(go version)"
info "Node: $(node -v) / npm $(npm -v)"

info "Construindo frontend estático (web/)..."
(
  cd web
  if [ "$SKIP_NPM_CI" != "1" ]; then
    npm ci
  fi
  npm run build:static
)

[ -d web/out ] || die "web/out não foi gerado — falhou o build:static"

info "Copiando web/out → server/webui/dist (necessário para -tags embedui)..."
rm -rf server/webui/dist
mkdir -p server/webui
cp -R web/out server/webui/dist

out_bin="dist/${ARCH}/artex"
mkdir -p "dist/${ARCH}"
info "Compilando binário Linux/${ARCH} com UI embutida → ${out_bin}"
CGO_ENABLED=0 GOOS=linux GOARCH="${ARCH}" \
  go build -tags embedui -trimpath -ldflags "-s -w -buildid=" \
  -o "${out_bin}" ./cmd/artex
ok "Binário: ${out_bin}"

node_vendor_dir="docker/deps/node"
node_dist="node-v${NODE_VERSION}-linux-${NODE_ARCH}.tar.xz"
node_tar="${node_vendor_dir}/${node_dist}"
node_url="https://nodejs.org/dist/v${NODE_VERSION}/${node_dist}"
mkdir -p "${node_vendor_dir}"

if [ -f "${node_tar}" ] && echo "${NODE_SHA256}  ${node_tar}" | sha256sum -c - >/dev/null 2>&1; then
  ok "Node tarball já verificado: ${node_tar}"
else
  info "Baixando Node oficial: ${node_url}"
  curl -fsSL -o "${node_tar}" "${node_url}"
  echo "${NODE_SHA256}  ${node_tar}" | sha256sum -c - || die "Checksum Node falhou"
  ok "Checksum Node OK"
fi

image="artex:${TAG}"
info "docker build --platform linux/${ARCH} -t ${image} ."
docker build --platform "linux/${ARCH}" -t "${image}" .
ok "Imagem pronta: ${image}"
info "Subir: docker compose up -d"
