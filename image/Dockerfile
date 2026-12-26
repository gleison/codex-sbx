FROM golang:1.26-bookworm AS network
WORKDIR /src
COPY network/ .
RUN CGO_ENABLED=0 go build -trimpath -o /codex-network .

FROM node:24-bookworm-slim

RUN apt-get update \
    && apt-get install -y --no-install-recommends bubblewrap ca-certificates curl git ripgrep util-linux \
    && apt-get clean \
    && find /var/lib/apt/lists -mindepth 1 -delete \
    && npm install --global @openai/codex \
    && git config --system --add safe.directory /workspace \
    && groupmod --new-name agent node \
    && usermod --login agent --home /home/agent --move-home node \
    && install -d -o agent -g agent /run/codex-network \
    && find / -xdev -type f -perm /6000 -exec chmod a-s {} + \
    && ! command -v sudo

COPY --from=network /codex-network /usr/local/bin/codex-network
COPY --chmod=755 check-workspace /usr/local/bin/check-workspace
ENV HOME=/state CODEX_HOME=/state
WORKDIR /workspace
USER agent:agent
ENTRYPOINT ["/usr/local/bin/check-workspace"]
CMD ["codex"]
