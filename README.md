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

O contêiner roda com usuário sem privilégios, sem `sudo` e sem acesso ao
socket Docker. Bash, Git, curl, ripgrep, Node.js, npm, Codex CLI e os
certificados de sistema estão disponíveis desde a primeira sessão. A raiz da
imagem é montada somente para leitura.
O estado local de cada projeto persiste entre execuções em `~/.local/state/codex-sbx`.

Para adicionar uma ferramenta de sistema, atualize `image/Dockerfile`, execute
`bash scripts/codex-sbx build` na raiz deste repositório e inicie uma nova
sessão com `codex-sbx run`.

## Autenticação

Faça login com o Codex instalado no host. Esta opção guarda a autenticação
no arquivo `auth.json` do Codex no host, inclusive quando ele estiver configurado
para usar um chaveiro do sistema.

```sh
codex -c 'cli_auth_credentials_store="file"' login
```

Depois, na raiz do projeto que deseja editar, execute `codex-sbx run`. O
lançador lê o `auth.json` do host e envia a chave de API ou o token de acesso
da sessão ChatGPT ao proxy por um canal privado. O proxy guarda a credencial
em memória volátil durante a sessão e usa o token de acesso nas chamadas ao
provedor. O token de renovação fica no host. Dentro do contêiner, o Codex
usa apenas o valor substituto `proxy-managed`.

O arquivo padrão fica em `~/.codex/auth.json` ou no diretório indicado por
`CODEX_HOME` no host. Use `CODEX_SBX_AUTH_FILE` para indicar outro arquivo
fora do projeto e do estado montado. Se o token expirar, renove a sessão no
host e inicie uma nova execução do kit.

Se você já fez login dentro do kit, retire o `auth.json` antigo do diretório
de estado antes de iniciar a autenticação externa.

Em um ambiente que fornece um proxy confiável com injeção de credenciais,
configure `CODEX_SBX_UPSTREAM_PROXY` com a URL desse proxy. Se ele usar uma
autoridade própria, forneça o certificado público PEM codificado em Base64 em
`CODEX_SBX_UPSTREAM_CA_B64`. Com `CODEX_SBX_UPSTREAM_PROXY` e sem
`CODEX_SBX_AUTH_FILE`, o lançador delega a autenticação de API ao upstream.
Se ambos forem definidos, o kit usa o arquivo indicado e encaminha as chamadas
autenticadas ao provedor pelo upstream confiável.

## Rede

O lançador inicia um proxy exclusivo da sessão. O Codex se conecta a ele por
um canal local e depende dele para acessar a rede. O proxy verifica HTTP na
porta 80 e HTTPS na porta 443. Na web pública, permite `GET` e `HEAD` sem corpo
e sem aprovação por domínio. URLs e cabeçalhos ainda podem carregar dados.
A política de rede do ambiente que executa o Docker também se aplica.

O proxy autoriza o envio às rotas de modelos e respostas da OpenAI para o
tipo de credencial da sessão. Para autorizar outros destinos públicos durante
a sessão, repita `--allow-send` antes dos argumentos do Codex. Cada permissão
vale para a origem exata, incluindo o esquema.

```sh
codex-sbx run --allow-send https://api.example.com -- --search
```

O modo `workspace-write` do Codex recebe acesso à rede pelo proxy. Em hosts
nos quais o sandbox interno do Codex não consegue iniciar seus comandos, o
modo explícito `codex-sbx run --sandbox danger-full-access` usa o isolamento
do contêiner para executar ferramentas. Ele dá aos comandos os mesmos acessos
ao workspace e ao estado local que o processo do Codex tem no contêiner.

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
bash tests/docker-network.sh
bash tests/docker-auth.sh
```

O teste de Git cria um repositório descartável, confere a versão do Codex,
as ferramentas pré-instaladas e suas permissões, a ausência de `sudo` e o
isolamento do daemon Docker. Também verifica se as edições aparecem no host,
se as tentativas de alterar `.git` são bloqueadas e se um commit parcial feito
no host fica visível no contêiner ativo. O repositório temporário é criado no
seu diretório pessoal por padrão.
Se o Docker compartilhar outro caminho, indique-o em `CODEX_SBX_TEST_ROOT`.

O teste de rede consulta uma documentação e uma busca públicas, verifica os
bloqueios e confirma que outro contêiner mantém o acesso quando o proxy da
sessão para. Para usar páginas acessíveis pela política do host, configure
`CODEX_SBX_TEST_DOCUMENT` e `CODEX_SBX_TEST_SEARCH`.

O teste de autenticação usa OpenSSL para preparar um provedor simulado.
Ele executa o Codex em Docker com uma chave de API e um token ChatGPT
fictícios e verifica que nenhuma dessas credenciais chega ao contêiner do agente.
O teste usa o isolamento do Docker e aceita hosts que restringem a criação de
namespaces pelo sandbox interno do Codex.

Os testes locais do proxy também verificam HTTP, HTTPS e a recepção de um
POST autorizado com dados fictícios. Com Go instalado, execute `go test ./...`
no diretório `image/network`.
