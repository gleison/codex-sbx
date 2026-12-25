#!/bin/bash
set -euo pipefail

source_dir=$(cd -P "$(dirname "$0")" && pwd)
launcher_dir=${CODEX_SBX_INSTALL_DIR:-"$HOME/.local/bin"}
mkdir -p "$launcher_dir"
launcher_dir=$(cd -P "$launcher_dir" && pwd)
case "$launcher_dir/" in
    "$source_dir/"*)
        printf 'Escolha um diretório de instalação fora do repositório.\n' >&2
        exit 1
        ;;
esac

install -m 755 "$source_dir/scripts/codex-sbx" "$launcher_dir/codex-sbx"
printf 'Lançador instalado em %s\n' "$launcher_dir/codex-sbx"
printf 'Na raiz do projeto que deseja editar, execute:\n  %q run\n' "$launcher_dir/codex-sbx"
