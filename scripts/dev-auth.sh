#!/bin/sh
set -eu

profile=.dev-data/auth-stand
network=vela-dev-network
label=org.vela.auth-stand=dev

remove() {
    for name in vela-dev vela-dev-auth; do
        owner=$(docker inspect --format '{{ index .Config.Labels "org.vela.auth-stand" }}' "$name" 2>/dev/null) || continue
        if [ "$owner" != dev ]; then
            echo "Container $name belongs to another project" >&2
            exit 1
        fi
        docker rm -f "$name" >/dev/null
    done
}

if [ "${1:-}" = stop ]; then
    remove
    exit
fi

umask 077
mkdir -p "$profile"
if [ ! -s "$profile/client-secret" ]; then
    openssl rand -hex 32 >"$profile/client-secret"
fi
remove
docker network inspect "$network" >/dev/null 2>&1 || docker network create --label "$label" "$network" >/dev/null
for volume in auth-data file-data socket secret; do
    docker volume create --label "$label" "vela-dev-$volume" >/dev/null
done
docker run --rm -i --network none -v vela-dev-secret:/secrets alpine:3.23 sh -ec '
    umask 077
    cat > /secrets/client-secret
    chown 65532:65532 /secrets /secrets/client-secret
    chmod 700 /secrets
' <"$profile/client-secret"
docker run -d --name vela-dev-auth --label "$label" --network "$network" --network-alias auth.localhost \
    -p 127.0.0.1:9090:9090 -v vela-dev-auth-data:/data -v vela-dev-socket:/socket \
    -v vela-dev-secret:/secrets:ro -e VELA_AUTH_INSECURE=on -e VELA_AUTH_ISSUER=http://auth.localhost:9090 \
    -e VELA_AUTH_CLIENT_URL=http://vela.localhost:8080 -e VELA_AUTH_CLIENT_SECRET_FILE=/secrets/client-secret \
    "${VELA_DEV_AUTH_IMAGE:-vela-auth:local}" >/dev/null
docker run -d --name vela-dev --label "$label" --network "$network" --network-alias vela.localhost \
    -p 127.0.0.1:8080:8080 -v vela-dev-file-data:/data -v vela-dev-socket:/socket \
    -e VELA_STORAGE=fs -e VELA_AUTH_SOCKET=/socket/admin.sock "${VELA_DEV_IMAGE:-vela:dev}" >/dev/null
printf '%s\n' 'Files http://vela.localhost:8080' 'Accounts http://auth.localhost:9090/login' \
    'Create an account with docker exec vela-dev velad user create alice'
