FROM golang:1.27

RUN apt-get update && apt-get install -y \
    ca-certificates \
    curl \
    git \
    gnupg \
    make \
    sudo

RUN curl -fsSL https://www.postgresql.org/media/keys/ACCC4CF8.asc \
    | gpg --dearmor -o /usr/share/keyrings/postgresql.gpg \
    && echo "deb [signed-by=/usr/share/keyrings/postgresql.gpg] https://apt.postgresql.org/pub/repos/apt $(. /etc/os-release && echo "$VERSION_CODENAME")-pgdg main" \
    > /etc/apt/sources.list.d/postgresql.list \
    && apt-get update \
    && apt-get install -y --no-install-recommends postgresql-18 postgresql-client-18 \
    && rm -rf /var/lib/apt/lists/*

RUN curl -fsSL https://packages.cloud.google.com/apt/doc/apt-key.gpg \
    | gpg --dearmor -o /usr/share/keyrings/cloud.google.gpg \
    && echo "deb [signed-by=/usr/share/keyrings/cloud.google.gpg] https://packages.cloud.google.com/apt cloud-sdk main" \
    > /etc/apt/sources.list.d/google-cloud-sdk.list \
    && apt-get update \
    && apt-get install -y --no-install-recommends google-cloud-cli \
    && rm -rf /var/lib/apt/lists/*

ARG USERNAME=vscode
ARG USER_UID=1000
ARG USER_GID=$USER_UID
RUN groupadd --gid $USER_GID $USERNAME \
    && useradd --uid $USER_UID --gid $USER_GID --create-home --shell /bin/bash $USERNAME

RUN printf '%s\n' \
    "$USERNAME ALL=(root) NOPASSWD: /usr/bin/pg_ctlcluster 18 main status, /usr/bin/pg_ctlcluster 18 main start" \
    "$USERNAME ALL=(postgres) NOPASSWD: /usr/bin/psql -X --set ON_ERROR_STOP=1 --dbname postgres" \
    > /etc/sudoers.d/zz-tabiri-postgres \
    && chmod 0440 /etc/sudoers.d/zz-tabiri-postgres \
    && visudo -cf /etc/sudoers.d/zz-tabiri-postgres

COPY vscode-agent-ssh /usr/local/bin/vscode-agent-ssh
RUN chmod 755 /usr/local/bin/vscode-agent-ssh

WORKDIR /workspace
