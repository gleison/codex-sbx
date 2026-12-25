# codex-sbx

Execute o Codex em um contêiner Docker com acesso direto ao projeto. As
edições aparecem no host, onde você pode revisar as mudanças, selecionar
trechos com `git add -p` e fazer commits. O diretório `.git` fica disponível
para leitura dentro do contêiner.

## Instalação

Você precisa de Bash, Git e Docker. O contexto Docker ativo deve ter acesso
ao diretório do projeto. Na raiz deste repositório, construa a imagem e
instale o lançador:

```sh
bash scripts/codex-sbx build
bash install.sh
```

O instalador copia o lançador para `~/.local/bin/codex-sbx`, fora do projeto
que o agente pode editar. Para atualizar a cópia instalada, rode
`bash install.sh` novamente. Se quiser usar outro destino, defina
`CODEX_SBX_INSTALL_DIR`.

## Uso

Entre na raiz do projeto que quer editar e execute:

```sh
codex-sbx run
```

Se `~/.local/bin` estiver fora do seu `PATH`, use
`"$HOME/.local/bin/codex-sbx" run`. Para conferir a versão do Codex
na imagem, execute `codex-sbx run --version`.

O contêiner roda com usuário sem privilégios e sem acesso ao socket Docker.
A rede fica desabilitada, portanto o login e as chamadas ao modelo estão
indisponíveis. O estado local de cada projeto persiste entre execuções em
`~/.local/state/codex-sbx`.

## Proteção do Git

O lançador monta o workspace com escrita e todo o diretório `.git` como
somente leitura em um ponto de montagem próprio. O contêiner verifica as duas
montagens antes de iniciar o Codex. Essa abordagem foi inspirada no
[pi-docker](https://github.com/just-me-dot-dev/pi-docker/blob/main/lib/git.sh).

Use um repositório com diretório `.git` próprio. O lançador recusa
worktrees que usam um arquivo `.git`, links simbólicos e hard links dentro
de `.git` e repositórios que usam `commondir` ou `alternates` para acessar
metadados ou objetos fora do diretório.

## Testes

Depois de construir a imagem, rode:

```sh
bash tests/docker-git.sh
```

O teste cria um repositório descartável, confere a versão do Codex e verifica
se as edições aparecem no host, se as tentativas de alterar `.git` são
bloqueadas e se um commit parcial feito no host fica visível no contêiner
ativo. O repositório temporário é criado no seu diretório pessoal por padrão.
Se o Docker compartilhar outro caminho, indique-o em `CODEX_SBX_TEST_ROOT`.
