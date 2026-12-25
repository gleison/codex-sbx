FROM node:24-bookworm-slim

RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates git util-linux \
    && apt-get clean \
    && find /var/lib/apt/lists -mindepth 1 -delete \
    && npm install --global @openai/codex \
    && git config --system --add safe.directory /workspace \
    && find / -xdev -type f -perm /6000 -exec chmod a-s {} +

COPY --chmod=755 check-workspace /usr/local/bin/check-workspace
ENV HOME=/state CODEX_HOME=/state
WORKDIR /workspace
USER 1000:1000
ENTRYPOINT ["/usr/local/bin/check-workspace"]
CMD ["codex"]
