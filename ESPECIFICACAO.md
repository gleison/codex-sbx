# Melhorias de segurança do codex-sbx

## Convenção para as implementações

Este arquivo concentra a numeração, o escopo, os critérios de aceite, as decisões e o estado das implementações. Registre aqui a relação entre cada item e os arquivos que o implementam ou testam. Nos demais arquivos, descreva apenas o comportamento ou o uso do projeto. Use nomes de imagens, arquivos, testes e comandos que expressem sua função. Mantenha as referências aos itens e ao andamento do trabalho neste arquivo, inclusive ao comentar código ou escrever mensagens de execução.

## 01 — Proteger todo o diretório `.git/`

**Implementado com Docker.** A configuração com Docker Sandboxes foi descartada para este item porque a montagem sobreposta com `:ro` não comprovou o isolamento da exportação gravável. Os itens seguintes preservam as decisões anteriores e precisam ser revisados nos pontos que dependem do `sbx` quando forem implementados.

Manter o workspace em modo direto para que as edições apareçam imediatamente no host. O usuário seleciona as alterações e faz os commits no host, sem precisar de credenciais Git no contêiner.

O contêiner deve poder ler todo o `.git/`, com criação, alteração, exclusão, renomeação e substituição bloqueadas em toda a árvore, inclusive no próprio `.git/`.

### Implementação

O inicializador monta o workspace com escrita e todo o `.git/` separadamente em modo somente leitura. A imagem executa como usuário comum com a raiz somente leitura, sem capacidades Linux e sem acesso ao daemon Docker. A inicialização falha se as montagens esperadas estiverem ausentes. Links e configurações de armazenamento Git externo são recusados para evitar caminhos alternativos. O fluxo usa a CLI Docker nos hosts suportados.

O lançador em `scripts/codex-sbx` constrói e usa a imagem `codex-sbx:local`. O nome anterior, `codex-sbx:item-01`, identificava a etapa de desenvolvimento. A imagem em `image/Dockerfile` executa a verificação em `image/check-workspace`. O `install.sh` instala o lançador fora do workspace. O teste de aceite fica em `tests/docker-git.sh`.

### Critérios de aceite

Validar em um repositório descartável com `bash tests/docker-git.sh`.

- Uma edição no contêiner aparece imediatamente no host e pode ser consultada com `git diff`.
- Tentativas de escrita em `.git/config`, `.git/hooks/` e `.git/refs/`, remoção de metadados, renomeação e substituição de `.git/` e inclusão de alterações com `git add` falham.
- Com o contêiner ativo, o usuário consegue selecionar trechos com `git add -p` e fazer um commit no host. O novo commit aparece em `git log` no contêiner.

O protótipo das montagens passou no Colima, com o commit do host visível após 1 segundo de espera. O teste de aceite com a imagem do Codex e a mesma configuração de montagem do inicializador passou no Docker Engine usado no desenvolvimento e no host com Colima. O isolamento de rede do contêiner é preservado no item 02.

## 02 — Controlar a saída de rede pelo kit

**Filtro de rede e isolamento de credenciais implementados e validados para o kit Docker.**

As restrições são definidas no kit e valem para as sessões iniciadas por ele. A política do host e as dos demais kits e sandboxes continuam sendo aplicadas. O filtro segue o [nível 2 do pi-docker](https://just-me.dev/blog/pi-docker-network.html). A web pública aceita GET e HEAD sem corpo e sem aprovação por domínio pelo kit. Outros métodos e requisições com corpo são permitidos para os serviços do Codex e para origens autorizadas pelo usuário.

O desenho original contava com a injeção de credenciais do Docker Sandboxes. A troca de runtime para proteger o `.git/` preserva o requisito de manter a credencial da conta fora do alcance do agente. O fluxo de autenticação precisa guardar e usar chaves de API, tokens de acesso e tokens de renovação fora do contêiner do agente, com injeção limitada às chamadas autorizadas ao provedor. A proteção do `.git/` do item 01 também se aplica a uma sessão autenticada. [Injeção de credenciais do Docker Sandboxes](https://docs.docker.com/sandboxes/credentials/injection/)

### Implementação

O lançador em `scripts/codex-sbx` inicia um proxy por sessão e mantém o contêiner do Codex com `--network none`. O proxy é acessado por um socket Unix em um volume montado somente para leitura no agente. O agente continua sem acesso ao daemon Docker. A imagem em `image/Dockerfile` constrói o proxy e o retransmissor em `image/network/`. A inicialização passa pelo retransmissor em `image/check-workspace`.

O proxy filtra cada requisição HTTP e termina o TLS dos túneis HTTPS para aplicar a mesma regra. A chave da autoridade certificadora nasce e fica na memória do proxy. O volume expõe apenas o socket e o certificado público da sessão. O proxy conecta ao endereço público que validou após a resolução DNS, sem resolver o nome novamente na conexão direta. O proxy não registra credenciais nem conteúdo. O usuário pode autorizar origens HTTP na porta 80 ou HTTPS na porta 443 antes da sessão com `--allow-send`. O encadeamento opcional com um proxy confiável fica restrito às chamadas autenticadas ao provedor.

O lançador usa a sessão do Codex no host ou delega a autenticação ao proxy upstream. Em `image/network/credentials.go`, o proxy carrega somente a chave de API ou o token de acesso e o identificador da conta, em uma montagem temporária privada. O agente recebe o valor substituto `proxy-managed`. O proxy injeta a credencial apenas para métodos e rotas de modelos e respostas do provedor selecionado. Tokens de renovação ficam no host. O lançador exige que o arquivo de origem esteja fora do workspace e do estado montado e bloqueia o uso de um `auth.json` antigo no estado do agente.

### Critérios de aceite e validação

- `tests/docker-network.sh` confirmou busca e leitura pública em um destino sujeito à política do host. Confirmou o bloqueio de POST, PUT, DELETE e GET com corpo, a rejeição de um nome resolvido para um endereço privado e a ausência de saída direta com o proxy ativo e parado.
- `image/network/proxy_test.go` confirmou a política em HTTP e HTTPS, incluindo HEAD, corpos com codificação chunked e o recebimento de um POST autorizado com dados fictícios.
- O teste em Docker confirmou que um contêiner fora do kit manteve o acesso durante o teste. As regras globais não foram editadas. O agente não possui cliente ou socket Docker, portanto builds ou serviços Compose iniciados pelo agente permanecem indisponíveis nesta arquitetura. Qualquer futura concessão de acesso ao daemon precisa validar esses caminhos antes de habilitá-los.
- O usuário confirmou uma conversa com o modelo usando `codex-sbx run` e o login já ativo no Codex do host.
- `tests/docker-auth.sh` executou o Codex em Docker e obteve respostas de um provedor simulado tanto com chave de API quanto com sessão ChatGPT. As credenciais fictícias ficaram fora das montagens, do ambiente e do estado acessíveis ao agente.
- `image/network/credentials_test.go` confirmou a injeção só nas rotas autorizadas, inclusive com outro destino liberado para envio. Também verificou que um erro que contém a credencial do provedor é substituído antes de chegar ao agente. O item 09 deve automatizar essas verificações.
- `tests/docker-git.sh` continua validando a proteção de todo o `.git/`.

### Viabilidade e limites

O [network-policy@2](https://github.com/docker/sandbox-kit-spec/blob/v3.0.0-m.13/docs/spec/capabilities/com.docker.sandbox/network-policy@2.md) filtra método e caminho no runtime local, mas exige hosts literais nas permissões por método e não possui condição para corpo vazio. A [precedência das regras](https://docs.docker.com/sandboxes/network-access/) também impede revogar permissões globais acrescentando permissões mais estreitas. Por isso, o kit usa o proxy próprio aprovado sobre a arquitetura Docker adotada no item 01.

A URL e os cabeçalhos podem transmitir dados mesmo em um GET sem corpo. A filtragem também depende das permissões de rede do host. Nesta VM, o isolamento interno do Codex com bubblewrap falhou por falta de permissão para criar namespaces. Com o isolamento do contêiner selecionado explicitamente, um comando iniciado por `codex sandbox` conseguiu consultar a web pelo proxy. O lançador preserva a escolha de modo do Codex.

O login e a renovação da sessão ChatGPT são feitos no host. Cada nova execução do kit carrega a credencial disponível naquele momento.

O teste do encadeamento opcional com o proxy nativo alcançou a API de respostas da OpenAI via WebSocket e HTTPS. A credencial disponível na VM de desenvolvimento recebeu HTTP 401 por falta do escopo `api.responses.write`.

## 03 — Remover o sudo e pré-instalar ferramentas no kit

**Implementado na imagem Docker do kit.**

Executar o Codex como usuário sem privilégios administrativos e remover o `sudo` da imagem. Quando faltar uma ferramenta de sistema, atualizar a definição do kit, reconstruir a imagem e usar a nova versão do kit.

### Implementação

`image/Dockerfile` instala Bash e Node.js via imagem base e inclui Git, curl, ripgrep, certificados de sistema, bubblewrap, util-linux e Codex CLI na construção. A imagem define `agent` (UID 1000) como usuário padrão. O lançador usa o UID e o GID do usuário do host para preservar o acesso às montagens e mantém a raiz somente leitura. O build verifica a ausência de `sudo`. `image/check-workspace` confere o UID e a ausência de `sudo` antes de executar o Codex.

### Critérios de aceite e validação

- `tests/docker-git.sh` passou no Docker Engine 29.10.2. Ele inicia contêineres novos pelo lançador e verifica a execução do Codex com UID diferente de zero, a ausência de `sudo`, a disponibilidade das ferramentas e a proteção de seus binários e diretórios. O teste exercita uma busca com `rg` e confirma que a tentativa de alterar seu binário falha.
- O mesmo teste confirmou a ausência do cliente, do socket e de `DOCKER_HOST` no contêiner do agente. `tests/docker-network.sh` e `tests/docker-auth.sh` continuaram passando. O item 04 registra o alcance dos privilégios quando se concede acesso ao daemon.

## 04 — Preservar o Docker com isolamento de privilégios

**Objetivo aprovado. Implementação pendente.**

Manter Docker CLI, BuildKit e Docker Compose para construir e testar imagens, inclusive as do próprio kit, e executar testes de integração.

### Implementação

Manter o daemon nativo do Docker Sandboxes (opção A). Adiar a avaliação de um daemon separado ou rootless.

### Critérios de aceite

- Construir e executar uma imagem do kit sem `sudo` e validar seu funcionamento.
- Subir um serviço com Docker Compose, testar a comunicação e remover os recursos do teste.
- Confirmar que o agente usa o daemon da microVM e não tem acesso ao daemon do host. Documentar o alcance dos privilégios na microVM.

### Viabilidade

**Isolamento do host documentado. Risco administrativo dentro da microVM aceito.** A [microVM local](https://docs.docker.com/sandboxes/security/isolation/) tem kernel e daemon próprios. No ambiente nativo avaliado, o Engine 29.10.2 roda como root e o usuário pertence ao grupo docker com escrita no socket. Buildx e Compose estão instalados. Acesso pleno a esse daemon concede privilégios administrativos dentro da VM mesmo sem `sudo`. O lançador Docker adotado nos itens 01 a 03 mantém o daemon fora do alcance do contêiner do agente.

Reavaliar a arquitetura se for observada tentativa de obter privilégios por meio do daemon. A escolha não inclui monitoramento automático. O acesso administrativo na microVM impede tratar controles aplicados apenas ao processo do agente como garantias para todo o sandbox. Manter os testes dos itens 01 e 02 e registrar qualquer incompatibilidade antes de liberar o ambiente protegido.

## 05 — Proteger arquivos de sistema com permissões do Linux

**Opção A aprovada. Implementação pendente.**

Manter a raiz gravável no ambiente nativo do sbx. Usar propriedade e permissões do Linux para impedir que o usuário comum do Codex altere binários, configurações de sistema e seus diretórios. Não introduzir um container adicional para o agente.

### Critérios de aceite

- Verificar como usuário do Codex que os arquivos protegidos e seus diretórios não permitem escrita nem substituição, inclusive por permissões de grupo.
- Validar que o agente consegue editar o projeto, instalar dependências locais e retomar sessões, preservando a proteção do item 01.
- Repetir os testes do item 04 sem `sudo`.

### Viabilidade

A raiz atual é gravável. O [catálogo de capacidades](https://docs.docker.com/sandboxes/kits/author/capabilities/) não documenta montagem da raiz em modo somente leitura. Configurar as permissões na construção da imagem e conferir novamente após a inicialização. A proteção vale para o usuário comum e está sujeita ao risco administrativo aceito no item 04.

## 06 — Prevenir a elevação de privilégios

**Escopo revisado e aprovado. Implementação pendente.**

Iniciar o Codex com `setpriv --no-new-privs` e remover os bits setuid e setgid dos executáveis da imagem ao final do build. Dispensar `cap-drop ALL` nesta etapa.

### Critérios de aceite

- Verificar no processo do Codex e em um subprocesso que `NoNewPrivs=1` e `CapEff=0` em `/proc/<pid>/status`. Registrar `CapBnd` para diagnóstico, sem exigir valor zero.
- Verificar que a imagem final do kit não contém executáveis com setuid ou setgid.
- Repetir os testes do item 04 com os controles ativos.

### Viabilidade

O processo original apresentou `NoNewPrivs=0`. Um subprocesso de teste iniciado com `setpriv --no-new-privs` apresentou `NoNewPrivs=1`, `CapEff=0` e `CapBnd=000001ffffffffff`. Validar a inicialização real do Codex no kit. A proteção é herdada pelos descendentes do processo e não restringe o daemon Docker independente do item 04.

## 07 — Limites de recursos

**Fora do escopo.** Manter o gerenciamento padrão do Docker Sandboxes, sem limites adicionais no kit.

## 08 — Priorizar atualizações de segurança

**Opção A aprovada. Implementação pendente.**

Reconstruir semanalmente a imagem no GitHub Actions e executar os testes do item 09 disponíveis no runner antes de disponibilizá-la. Ao iniciar, o script do host deve comparar a versão instalada com a última validada. Se houver atualização, informar as versões, alertar sobre a possível perda de estado interno e perguntar se o usuário deseja recriar o sandbox.

Evitar o congelamento geral de versões da imagem base, das ferramentas e do Codex CLI. Priorizar correções de segurança, aceitando o risco de incompatibilidades. Preservar a execução sem `sudo` e as permissões do item 05.

### Critérios de aceite

- Verificar como cada componente recebe atualizações e identificar quais exigem reconstruir o kit ou recriar o sandbox.
- Recriar somente após confirmação explícita. Em caso de recusa, ausência de resposta ou falha na consulta, preservar a instância e informar o resultado.
- Registrar as versões efetivamente instaladas e repetir os testes de compatibilidade após uma atualização.

### Viabilidade

**Viável mediante renovação do ambiente.** A [documentação das imagens](https://docs.docker.com/sandboxes/kits/author/base-images/) não inclui o template Codex entre os reconstruídos regularmente. Usar uma base mantida, atualizar a base e instalar a versão estável do Codex e pacotes de sistema durante a reconstrução. Pela [documentação da CLI](https://docs.docker.com/sandboxes-cli/use-kits/), testar o kit atualizado em uma instância nova. Reiniciar a existente não aplica a imagem nova.

## 09 — Automatizar os testes de segurança e publicar o kit

**Estratégia aprovada. Implementação pendente.**

Manter uma única suíte com dois grupos de testes.

- **Imagem.** Executar localmente e no GitHub Actions a construção da imagem, a verificação de permissões e ausência de `sudo`, a análise de vulnerabilidades com Trivy e a validação de Dockerfiles e scripts com Hadolint e ShellCheck, quando aplicáveis.
- **Integração com o sbx.** Validar localmente o isolamento de credenciais com dados fictícios e os controles dos itens 01 a 06. Executar também no GitHub Actions os testes compatíveis com o ambiente do runner. Manter no host as verificações que dependem da configuração local.

### Critérios de aceite

- Documentar como executar cada grupo localmente após atualizar o kit.
- Em cada pull request, executar os testes da imagem e os testes de integração compatíveis. Distinguir testes ignorados de testes aprovados e informar o motivo de cada omissão.
- Executar semanalmente no GitHub Actions uma varredura com Trivy, mesmo sem alterações no repositório, e disponibilizar o relatório.

### Viabilidade

**Viável separar os testes.** Em runner Linux com Docker, construir a imagem de trabalho sem credenciais reais, validar permissões e executar os verificadores do item 09. Verificar previamente se a base exige autenticação para leitura em PRs externos. Na execução semanal, analisar também a imagem em uso identificada pelo digest, quando disponível, para detectar vulnerabilidades que uma reconstrução já corrigiu. O digest serve para rastreamento. Reservar os testes de montagem, políticas e microVM ao host até confirmar suporte no runner. Sem imagem customizada ou CLI local, esses testes ainda não foram executados.

### Distribuição pública aprovada

Publicar o kit em `ghcr.io/gleison/codex-sbx` com visibilidade pública. A visibilidade do repositório de código permanece inalterada. Seguir a [documentação de distribuição do sbx](https://docs.docker.com/sandboxes/kits/author/distribute/) para gerar a imagem OCI do kit v3 com Buildx a partir do descritor YAML.

- Executar a publicação semanal a partir da branch padrão após os testes automatizados deste item passarem. Usar o `GITHUB_TOKEN` com `packages: write` somente no job de publicação. Pull requests apenas executam testes.
- Excluir credenciais, chaves privadas e dados locais do contexto de construção e das camadas publicadas.
- Registrar o digest de cada versão validada. O script do host deve comparar digests para detectar atualizações, inclusive quando a tag for reutilizada.
- Na primeira publicação, conferir a visibilidade do pacote no GHCR e ajustá-la para pública se necessário. Verificar o download sem autenticação e a criação de um sandbox de teste pela referência publicada.

## Segunda etapa — Itens adiados

- **10 — Mascaramento de dados sensíveis.** Avaliar o mascaramento de credenciais, tokens e strings de conexão antes do envio ao provedor de IA.
- **11 — Detecção de prompt injection.** Avaliar a análise do conteúdo recebido da internet por um classificador. A primeira etapa mantém o nível 2 definido no item 02.
