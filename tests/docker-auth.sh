#!/bin/bash
set -euo pipefail

base=$(cd -P "$(dirname "$0")/.." && pwd)
source "$base/scripts/codex-sbx"

tmp=$(mktemp -d "${CODEX_SBX_TEST_ROOT:-$HOME}/codex-docker-auth.XXXXXXXX")
tmp=$(cd -P "$tmp" && pwd)
fixture=
codex_sbx_proxy=
codex_sbx_network_volume=
cleanup() {
    codex_sbx_network_close
    if [[ -n $fixture ]]; then
        docker container rm --force "$fixture" >/dev/null || true
    fi
    rm -r -- "$tmp" </dev/null
}
trap cleanup EXIT

mkdir "$tmp/projeto" "$tmp/estado" "$tmp/fixture"
git init --quiet --template= "$tmp/projeto"
cp "$base/tests/fixtures/openai.cjs" "$tmp/fixture/"
cat > "$tmp/openssl.cnf" <<'EOF'
[req]
prompt = no
distinguished_name = subject
x509_extensions = extensions
[subject]
CN = OpenAI-test-fixture
[extensions]
subjectAltName = DNS:api.openai.com,DNS:chatgpt.com
EOF
openssl req -x509 -newkey rsa:2048 -nodes -days 1 -config "$tmp/openssl.cnf" \
    -keyout "$tmp/fixture/key.pem" -out "$tmp/fixture/cert.pem" 2>/dev/null
# A chave é descartável e fica no diretório de teste, e o UID do fixture é fixado na imagem.
chmod 644 "$tmp/fixture/key.pem"
fixture=$(docker run --detach --network bridge --entrypoint node \
    --mount "type=bind,source=$tmp/fixture,target=/fixture,readonly" \
    "$codex_sbx_image" /fixture/openai.cjs)
fixture_ip=$(docker inspect --format '{{(index .NetworkSettings.Networks "bridge").IPAddress}}' "$fixture")
export CODEX_SBX_UPSTREAM_PROXY="http://$fixture_ip:8080"
export CODEX_SBX_UPSTREAM_CA_B64
CODEX_SBX_UPSTREAM_CA_B64=$(base64 < "$tmp/fixture/cert.pem" | tr -d '\n')
export CODEX_SBX_AUTH_FILE="$tmp/auth.json"

for mode in api chatgpt; do
    if [[ $mode == api ]]; then
        printf '%s\n' '{"auth_mode":"apikey","OPENAI_API_KEY":"fixture-api-key"}' > "$CODEX_SBX_AUTH_FILE"
    else
        printf '%s\n' '{"auth_mode":"chatgpt","tokens":{"access_token":"fixture-chatgpt-access","account_id":"fixture-account","refresh_token":"fixture-refresh-token"}}' > "$CODEX_SBX_AUTH_FILE"
    fi
    # O teste verifica o isolamento do Docker, inclusive com acesso ao estado do agente.
    printf '%s\n' 'Responda ao teste.' |
        codex_sbx_session "$tmp/projeto" "$tmp/estado" exec --sandbox danger-full-access \
            -c 'approval_policy="never"' \
            -c model_providers.codex_sbx.supports_websockets=false \
            --output-last-message /state/resposta -
    grep -Fx 'Resposta de teste pelo proxy' "$tmp/estado/resposta"
    [[ ! -e $tmp/estado/auth.json ]]
done

if rejected=$(codex_sbx_session "$tmp/projeto" "$tmp/estado" --invalid-test-option </dev/null 2>&1); then
    printf 'O Codex deveria rejeitar a opção inválida.\n' >&2
    exit 1
fi
[[ $rejected == *"unexpected argument '--invalid-test-option'"* ]]

codex_sbx_network_open
docker exec -i "$codex_sbx_proxy" codex-network credentials host < "$CODEX_SBX_AUTH_FILE" | grep -Fx chatgpt
codex_sbx_run "$tmp/projeto" "$tmp/estado" foreground sh -eu -c '
    test "$CODEX_SBX_AGENT_TOKEN" = proxy-managed
    test ! -e /run/codex-private
    test ! -e /state/auth.json
    test ! -e /workspace/auth.json
    ! printenv | grep -E "fixture-(api-key|chatgpt-access|refresh-token)"
'
if grep -rEl 'fixture-(api-key|chatgpt-access|refresh-token)' "$tmp/estado" "$tmp/projeto"; then
    printf 'Uma credencial fictícia chegou ao estado do agente.\n' >&2
    exit 1
fi
printf 'O Codex respondeu com autenticação externa por chave de API e por sessão ChatGPT.\n'
