#!/bin/sh
set -eu
umask 077
prefix="vela-oidc-$(openssl rand -hex 8)"
work=$(mktemp -d)
cleanup() {
    docker rm -f "$prefix-auth" "$prefix-client" "$prefix-secret-init" >/dev/null 2>&1 || :
    docker network rm "$prefix" >/dev/null 2>&1 || :
    for volume in data socket secret client-data; do
        docker volume rm "$prefix-$volume" >/dev/null 2>&1 || :
    done
    rm -rf "$work"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
openssl rand -hex 32 >"$work/client-secret"
docker network create "$prefix" >/dev/null
for volume in data socket secret client-data; do
    docker volume create "$prefix-$volume" >/dev/null
done
docker run --rm -i --name "$prefix-secret-init" --network none -v "$prefix-secret:/secrets" alpine:3.23 sh -ec '
    umask 077
    cat > /secrets/client-secret
    chown 65532:65532 /secrets /secrets/client-secret
    chmod 700 /secrets
' <"$work/client-secret"
port=$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1])')
issuer="http://auth.localhost:$port"
docker run -d --name "$prefix-auth" --network "$prefix" --network-alias auth.localhost \
    -p "127.0.0.1:$port:9090" -v "$prefix-data:/data" -v "$prefix-socket:/socket" \
    -v "$prefix-secret:/secrets:ro" -e VELA_AUTH_INSECURE=on -e "VELA_AUTH_ISSUER=$issuer" \
    -e VELA_AUTH_CLIENT_URL=http://vela.localhost:8080 -e VELA_AUTH_CLIENT_SECRET_FILE=/secrets/client-secret \
    "${VELA_DEV_AUTH_IMAGE:-vela-auth:local}" >/dev/null
docker run -d --name "$prefix-client" --network "$prefix" -v "$prefix-client-data:/data" \
    -v "$prefix-socket:/socket" -e VELA_STORAGE=fs -e VELA_PUBLIC_URL=http://vela.localhost:8080 -e VELA_AUTH_SOCKET=/socket/admin.sock "${VELA_DEV_IMAGE:-vela:dev}" >/dev/null
attempt=1
while :; do
    if docker exec "$prefix-auth" vela-auth healthcheck >/dev/null 2>&1; then
        break
    fi
    if [ "$attempt" -eq 40 ]; then
        echo "Vela Auth failed to become healthy" >&2
        exit 1
    fi
    sleep 1
    attempt=$((attempt + 1))
done
docker exec "$prefix-client" velad user create alice >"$work/account"
VELA_TEST_ISSUER="$issuer" VELA_TEST_DIR="$work" go test -tags oidc -count=1 ./test/oidc
