#!/usr/bin/env bash

# Build the curated Ollama image, push it to a temporary TLS registry on
# loopback, and run the GPU provider smoke test against that digest.
# Run as the rootless Podman user. Set SMOKE_GPU_DEVICE to choose the CDI device.
set -euo pipefail

cd "$(dirname "$0")/../.."
export PATH=/usr/local/go/bin:$PATH

work=$(mktemp -d)
registry=
cleanup() {
    if [[ -n $registry ]]; then
        podman --remote=false rm --force --ignore --volumes "$registry" >/dev/null
    fi
    rm -rf -- "$work"
}
trap cleanup EXIT

openssl req -x509 -nodes -newkey rsa:2048 -days 1 -subj /CN=127.0.0.1 \
    -addext subjectAltName=IP:127.0.0.1 -keyout "$work/key.pem" -out "$work/cert.pem"
registry=$(podman --remote=false run --detach --rm --publish 127.0.0.1::5000 \
    --volume "$work:/certs:ro,Z" \
    --env REGISTRY_HTTP_TLS_CERTIFICATE=/certs/cert.pem \
    --env REGISTRY_HTTP_TLS_KEY=/certs/key.pem docker.io/library/registry:2)
address=$(podman --remote=false port "$registry" 5000/tcp)
curl --fail --silent --show-error --retry 5 --retry-connrefused \
    --cacert "$work/cert.pem" "https://$address/v2/" >/dev/null

image=localhost/provider-node-ollama:gpu-smoke
podman --remote=false build --tag "$image" --file containers/ollama/Containerfile containers/ollama
repository="$address/test/provider-node-ollama"
export SSL_CERT_FILE="$work/cert.pem"
podman --remote=false push --tls-verify=true --digestfile "$work/digest" "$image" "docker://$repository:smoke"
SMOKE_GPU=1 containers/ollama/provider-smoke-test.sh "$repository@$(cat "$work/digest")"
