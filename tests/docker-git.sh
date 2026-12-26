#!/bin/bash
set -euo pipefail

# Os testes de escrita usam um repositório descartável.
base=$(cd -P "$(dirname "$0")/.." && pwd)
source "$base/scripts/codex-sbx"

tmp=$(mktemp -d "${CODEX_SBX_TEST_ROOT:-$HOME}/codex-docker-git.XXXXXXXX")
container=
cleanup() {
    if [[ -n $container ]]; then
        docker container stop --time 1 "$container" >/dev/null || true
    fi
    # O Git cria objetos somente leitura. Evitar perguntas do rm no terminal.
    rm -r -- "$tmp" </dev/null
}
trap cleanup EXIT
cd -P "$tmp"
tmp=$PWD
mkdir projeto estado
cd projeto
project=$PWD
case "$tmp" in
    *','*|*'"'*|*$'\n'*) echo "Caminho incompatível com docker --mount." >&2; exit 1 ;;
esac

# Impedir que variáveis herdadas redirecionem o Git para outro repositório.
while IFS= read -r variable; do
    unset "$variable"
done < <(git rev-parse --local-env-vars)
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1

git init -q --template=
git config user.name Teste
git config user.email teste@example.invalid
mkdir -p .git/hooks
seq 20 > arquivo
git add arquivo
git -c core.hooksPath=/dev/null commit -qm inicial
initial=$(git rev-parse HEAD)

# Um link no workspace para os metadados contornaria a montagem somente leitura.
ln .git/config alias-config
if rejection=$(codex_sbx_run "$project" "$tmp/estado" foreground codex --version 2>&1); then
    printf 'O inicializador deveria recusar um hard link para .git.\n' >&2
    exit 1
fi
if [[ $rejection != *'.git contém links'* ]]; then
    printf 'Motivo inesperado ao testar um hard link para .git.\n%s\n' "$rejection" >&2
    exit 1
fi
printf 'Bloqueio esperado confirmado para hard link de .git/config.\n'
unlink alias-config

# Exercitar também a inicialização em primeiro plano usada pelo comando run.
codex_sbx_run "$project" "$tmp/estado" foreground codex --version | grep -E '^codex-cli [0-9]'
container=$(codex_sbx_run "$project" "$tmp/estado" detached sleep infinity)

inside() {
    docker exec "$container" "$@"
}

inside sh -eu -c '
    test "$(id -u)" -ne 0
    if command -v sudo >/dev/null 2>&1; then
        printf "O comando sudo está disponível no contêiner.\n" >&2
        exit 1
    fi
    test -z "$(command -v docker)"
    test ! -S /var/run/docker.sock
    test -z "${DOCKER_HOST:-}"
    git rev-parse HEAD
' | grep -Fx "$initial"
printf 'Ausência de sudo confirmada no contêiner do agente.\n'
printf 'Contêiner ativo com o repositório descartável.\n'

inside sh -eu -c 'sed -i "1s/^/A/;20s/^/B/" arquivo; git diff' | grep -Fx '+A1'
grep -qx A1 arquivo
printf 'Edição do contêiner visível no host.\n'

inside sh -eu -c '
    export LC_ALL=C
    reject() {
        expected=$1
        shift
        if message=$("$@" 2>&1); then
            printf "Operação deveria falhar: %s\n" "$*" >&2
            exit 1
        fi
        case "$message" in
            *"$expected"*) printf "Bloqueado: %s\n" "$*" ;;
            *) printf "Falha inesperada: %s\n" "$message" >&2; exit 1 ;;
        esac
    }
    for tool in sh bash git curl rg node npm codex bwrap findmnt; do
        binary=$(command -v "$tool")
        target=$(readlink -f "$binary")
        test -x "$binary"
        test ! -w "$target"
        test ! -w "${binary%/*}"
        test ! -w "${target%/*}"
    done
    test -s /etc/ssl/certs/ca-certificates.crt
    rg -qx A1 arquivo
    if touch "$(command -v rg)"; then
        printf "O agente conseguiu alterar o binário do ripgrep.\n" >&2
        exit 1
    fi
    printf "Ferramentas disponíveis e alteração de binário bloqueada.\n"
    reject "Read-only file system" sh -c "printf teste >> .git/config"
    reject "Read-only file system" touch .git/hooks/teste
    reject "Read-only file system" mkdir .git/refs/teste
    reject "Read-only file system" unlink .git/config
    reject "resource busy" mv -T .git git-movido
    mkdir substituto
    reject "resource busy" mv -T substituto .git
    reject "Read-only file system" git add -- arquivo
    git diff --cached --exit-code
'

printf 'y\nn\n' | git add -p arquivo
git -c core.hooksPath=/dev/null commit -qm parcial
git show HEAD:arquivo | grep -qx A1
git show HEAD:arquivo | grep -qx 20
git diff | grep -Fx '+B20'
expected=$(git rev-parse HEAD)
for elapsed in 0 1 2 3 4 5; do
    if actual=$(inside git log -1 --format=%H 2>&1) && [[ $actual == "$expected" ]]; then
        printf 'Teste de aceite aprovado. O commit parcial do host apareceu no contêiner.\n'
        if (( elapsed > 0 )); then
            printf 'O commit ficou visível após %s s de espera.\n' "$elapsed"
        fi
        exit 0
    fi
    if (( elapsed < 5 )); then sleep 1; fi
done

ref=$(git symbolic-ref HEAD)
printf 'O contêiner não leu o commit do host após 5 s.\n' >&2
printf 'Commit esperado no host: %s\nResultado no contêiner: %s\n' "$expected" "$actual" >&2
printf 'Referência no host:\n' >&2
ls -ldn ".git/$ref" >&2
cat ".git/$ref" >&2
printf 'Referência no contêiner:\n' >&2
inside sh -c 'id; cat .git/HEAD; ls -ldn "$1"; cat "$1"' sh ".git/$ref" >&2 || true
exit 1
