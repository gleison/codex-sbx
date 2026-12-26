#!/bin/bash
set -euo pipefail

base=$(cd -P "$(dirname "$0")/.." && pwd)
source "$base/scripts/codex-sbx"

# O tráfego público sai diretamente pelo proxy da sessão. O teste de autenticação configura seu próprio upstream.
unset CODEX_SBX_UPSTREAM_PROXY CODEX_SBX_UPSTREAM_CA_B64

tmp=$(mktemp -d "${CODEX_SBX_TEST_ROOT:-$HOME}/codex-docker-network.XXXXXXXX")
container=
private_peer=
test_network=
codex_sbx_proxy=
codex_sbx_network_volume=
cleanup() {
    if [[ -n $container ]]; then
        docker container rm --force "$container" >/dev/null || true
    fi
    if [[ -n $private_peer ]]; then
        docker container rm --force "$private_peer" >/dev/null || true
    fi
    codex_sbx_network_close
    if [[ -n $test_network ]]; then
        docker network rm "$test_network" >/dev/null || true
    fi
    rm -r -- "$tmp" </dev/null
}
trap cleanup EXIT

tmp=$(cd -P "$tmp" && pwd)
mkdir "$tmp/projeto" "$tmp/estado"
git init --quiet --template= "$tmp/projeto"

# Opcionalmente use uma documentação e uma busca acessíveis pela política do host.
document=${CODEX_SBX_TEST_DOCUMENT:-https://just-me.dev/blog/pi-docker-network.html}
search=${CODEX_SBX_TEST_SEARCH:-https://www.google.com/search?q=git+documentation}

outside() {
    docker run --rm --entrypoint curl "$codex_sbx_image" --noproxy '*' -fsS --max-time 10 "$document" >/dev/null
}
outside
codex_sbx_session "$tmp/projeto" "$tmp/estado" --version | grep -E '^codex-cli [0-9]'
codex_sbx_network_open
test_network=$(docker network create "${tmp##*/}")
private_peer=$(docker run --detach --network "$test_network" --network-alias fixture.example.org \
    --entrypoint node "$codex_sbx_image" \
    -e 'require("node:http").createServer((_, response) => response.end("fixture")).listen(80, "0.0.0.0")')
docker network connect "$test_network" "$codex_sbx_proxy"
docker exec "$codex_sbx_proxy" curl --noproxy '*' -fsS --retry 3 --retry-connrefused \
    --max-time 5 http://fixture.example.org/ | grep -Fx fixture
container=$(codex_sbx_run "$tmp/projeto" "$tmp/estado" detached sh -eu -c '
    printf "%s\n" "$HTTPS_PROXY" > /tmp/test-proxy
    printf "%s\n" "$CURL_CA_BUNDLE" > /tmp/test-ca
    exec sleep infinity
')

inside() {
    docker exec "$container" "$@"
}
for attempt in {1..20}; do
    if inside test -s /tmp/test-ca; then break; fi
    sleep 0.25
done

browse() {
    inside sh -eu -c 'exec curl --proxy "$(cat /tmp/test-proxy)" --noproxy ""         --cacert "$(cat /tmp/test-ca)" --silent --show-error --max-time 15 "$@"' sh "$@"
}

status() {
    browse --output /dev/null --write-out '%{http_code}' "$@"
}

for url in "$document" "$search"; do
    browse --fail "$url" >/dev/null
    browse --fail --head "$url" >/dev/null
    for method in POST PUT DELETE; do
        [[ $(status -X "$method" "$url") == 403 ]]
    done
    [[ $(status -X GET --data 'teste=ficticio' "$url") == 403 ]]
done
printf 'Leitura e busca funcionam. Métodos e corpos sem autorização foram bloqueados.\n'

[[ $(status http://127.0.0.1/) == 502 ]]
[[ $(status http://fixture.example.org/) == 502 ]]
inside test ! -S /var/run/docker.sock
inside sh -c '! command -v docker'
inside test ! -w /run/codex-network
if inside curl --noproxy '*' -ksS --max-time 3 https://1.1.1.1/ >/dev/null 2>&1; then
    printf 'Saída direta disponível.\n' >&2
    exit 1
fi

docker stop --time 1 "$codex_sbx_proxy" >/dev/null
if browse --fail "$document" >/dev/null 2>&1 ||
    inside curl --noproxy '*' -ksS --max-time 3 https://1.1.1.1/ >/dev/null 2>&1; then
    printf 'Saída disponível com o proxy parado.\n' >&2
    exit 1
fi
outside
printf 'Sem o proxy, o agente ficou sem acesso à rede. Outro contêiner manteve seu acesso.\n'
printf 'Teste de rede aprovado.\n'
