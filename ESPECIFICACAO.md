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

O protótipo das montagens passou no Colima, com o commit do host visível após 1 segundo de espera. O teste de aceite com a imagem do Codex e a mesma configuração de montagem do inicializador passou no Docker Engine usado no desenvolvimento e no host com Colima. A rede permanece desabilitada até o item 02.

## 02 — Controlar a saída de rede pelo kit

**Objetivo aprovado. Implementação pendente.**

As restrições devem ser definidas no kit e valer apenas para os sandboxes criados com ele. Preservar as políticas globais e as dos demais kits e sandboxes.

Adotar o [nível 2 do pi-docker](https://just-me.dev/blog/pi-docker-network.html). Permitir pesquisas e leitura da web pública por GET e HEAD sem corpo, sem aprovação por domínio. Permitir outros métodos e requisições com corpo apenas para os serviços necessários ao Codex e destinos explicitamente autorizados.

### Implementação

1. Verificar se o kit consegue restringir permissões globais herdadas e filtrar método e corpo em HTTP e HTTPS com recursos nativos do `sbx`.
2. Se necessário, avaliar um proxy obrigatório exclusivo do kit, com regras fora do controle do agente. Manter as restrições atuais até validar a filtragem.

### Critérios de aceite

- Pesquisar e consultar documentação pública sem aprovação por domínio.
- Em um destino de teste não autorizado para envio, permitir GET e HEAD sem corpo e bloquear POST, PUT, DELETE e GET com corpo. Verificar também um destino permitido pelas regras globais.
- Confirmar que o Codex funciona e que um destino autorizado recebe um POST de teste com dados fictícios.
- Confirmar que outro sandbox fora do kit mantém a política anterior.

**Limitação conhecida.** A URL de uma consulta pode transmitir dados mesmo em um GET sem corpo.

### Viabilidade

**O YAML sozinho não atende ao nível 2.** O [network-policy@2](https://github.com/docker/sandbox-kit-spec/blob/v3.0.0-m.13/docs/spec/capabilities/com.docker.sandbox/network-policy@2.md) filtra método e caminho no runtime local a partir da versão 0.45.0, mas exige hosts literais nas permissões por método e não possui condição para corpo vazio. Pela [precedência das regras](https://docs.docker.com/sandboxes/network-access/), negativas explícitas prevalecem, mas acrescentar permissões mais estreitas não revoga as globais.

**Proxy próprio aprovado (opção A).** O script de inicialização deve provisionar e verificar um proxy exclusivo do kit. Manter as regras e a chave da autoridade certificadora fora do alcance do agente e dos containers de teste. Distribuir apenas o certificado público necessário para validar HTTPS. Não registrar credenciais nem conteúdo de requisições.

A [arquitetura do sbx](https://docs.docker.com/sandboxes/security/isolation/) reserva a injeção de credenciais de IA ao proxy explícito nativo. Testar o encadeamento com esse proxy para o Codex. O proxy próprio não concede acesso a destinos bloqueados pelo sbx. Antes de ampliar qualquer permissão do kit, verificar que somente o proxy próprio pode usá-la.

Testar com dados fictícios a partir do agente, de um build e de um container iniciado por Compose. Verificar a filtragem com o proxy ativo e a ausência de saída direta quando ele estiver indisponível. Incluir destinos liberados globalmente e verificar que o DNS não abre acesso à rede privada.

Manter a política atual durante a investigação. Um proxy precisa inspecionar HTTPS e ser obrigatório também para os containers criados pelo agente. Configurar apenas variáveis de proxy não fornece essa garantia. Validar o bloqueio de saídas diretas sem alterar regras globais antes de liberar leitura ampla. Se isso não for possível, manter a aprovação por destino e registrar o nível 2 como pendente.

## 03 — Remover o sudo e pré-instalar ferramentas no kit

**Estratégia aprovada. Implementação pendente.**

Executar o Codex como usuário sem privilégios administrativos e remover o `sudo` da imagem. Quando faltar uma ferramenta de sistema, atualizar a definição do kit, reconstruir a imagem e usar a nova versão do kit.

### Critérios de aceite

- Em um sandbox novo, o Codex roda com UID diferente de zero e o comando `sudo` está ausente.
- As ferramentas previstas no kit estão disponíveis desde a primeira sessão, sem instalação manual.
- O agente não consegue alterar os binários de sistema pré-instalados.
- Verificar se o acesso ao daemon Docker permite obter privilégios administrativos no sandbox. Registrar o risco residual aceito no item 04. A ausência de sudo não garante isolamento administrativo dentro da microVM.

### Viabilidade

**Viável na imagem.** Os [requisitos da imagem base](https://docs.docker.com/sandboxes/kits/author/base-images/) permitem Linux próprio com usuário agent de UID 1000, diretório pessoal, shells, Git, curl e certificados. Instalar ferramentas durante o build e finalizar com `USER agent`, sem instalar sudo. Verificar também a imagem após a inicialização. A sessão atual contém `/usr/bin/sudo`. A garantia contra elevação depende do item 04.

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

**Isolamento do host documentado. Risco administrativo dentro da microVM aceito.** A [microVM local](https://docs.docker.com/sandboxes/security/isolation/) tem kernel e daemon próprios. Aqui o Engine 29.10.2 roda como root e o usuário pertence ao grupo docker com escrita no socket. Buildx e Compose estão instalados. Acesso pleno a esse daemon é incompatível com garantir privilégios mínimos dentro da VM apenas removendo sudo.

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
