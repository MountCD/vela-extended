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
if [ -L "$profile/client-secret" ]; then
    echo "Local client secret must be a regular file" >&2
    exit 1
fi
if [ ! -s "$profile/client-secret" ]; then
    secret_tmp=$(mktemp "$profile/client-secret.XXXXXX")
    trap 'rm -f "$secret_tmp"' EXIT
    openssl rand -hex 32 >"$secret_tmp"
    mv "$secret_tmp" "$profile/client-secret"
    trap - EXIT
fi
chmod 600 "$profile/client-secret"
remove
if owner=$(docker network inspect --format '{{ index .Labels "org.vela.auth-stand" }}' "$network" 2>/dev/null); then
    if [ "$owner" != dev ]; then
        echo "Network $network belongs to another project" >&2
        exit 1
    fi
else
    docker network create --label "$label" "$network" >/dev/null
fi
for volume in auth-data file-data socket secret; do
    name="vela-dev-$volume"
    if owner=$(docker volume inspect --format '{{ index .Labels "org.vela.auth-stand" }}' "$name" 2>/dev/null); then
        if [ "$owner" != dev ]; then
            echo "Volume $name belongs to another project" >&2
            exit 1
        fi
    else
        docker volume create --label "$label" "$name" >/dev/null
    fi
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
    -e VELA_STORAGE=fs -e VELA_PUBLIC_URL=http://vela.localhost:8080 -e VELA_AUTH_SOCKET=/socket/admin.sock "${VELA_DEV_IMAGE:-vela:dev}" >/dev/null
printf '%s\n' 'Files http://vela.localhost:8080' 'Accounts http://auth.localhost:9090/login' \
    'Create an account with docker exec vela-dev velad user create alice'
