FROM ubuntu:22.04
LABEL authors="arnav.bhattacharya@zinnia.com,satyam.srivastava1@zinnia.com"

ENV DEBIAN_FRONTEND=noninteractive \
    APT_LISTCHANGES_FRONTEND=none \
    CONFIG_PATH=/configs/dev.yaml

# Azure mirror + apt retries: fewer archive.ubuntu.com "unexpected size" / slow pulls on GHA
RUN --mount=type=cache,target=/var/cache/apt,sharing=locked \
    --mount=type=cache,target=/var/lib/apt,sharing=locked \
    set -eux; \
    find /etc/apt \( -name '*.list' -o -name '*.sources' \) -type f -print0 \
      | xargs -0r sed -i \
          -e 's|http://archive.ubuntu.com/ubuntu|http://azure.archive.ubuntu.com/ubuntu|g' \
          -e 's|http://security.ubuntu.com/ubuntu|http://azure.archive.ubuntu.com/ubuntu|g' \
          -e 's|https://archive.ubuntu.com/ubuntu|https://azure.archive.ubuntu.com/ubuntu|g' \
          -e 's|https://security.ubuntu.com/ubuntu|https://azure.archive.ubuntu.com/ubuntu|g'; \
    printf '%s\n' \
      'Acquire::Retries "6";' \
      'Acquire::http::Timeout "120";' \
      'Acquire::https::Timeout "120";' \
      > /etc/apt/apt.conf.d/99ci; \
    attempt=0; \
    until apt-get update; do \
      attempt=$((attempt + 1)); \
      [ "$attempt" -lt 6 ] || exit 1; \
      rm -rf /var/lib/apt/lists/partial; \
      sleep $((attempt * 5)); \
    done; \
    apt-get install -y --no-install-recommends -o Dpkg::Use-Pty=0 \
      python3 \
      python3-pip \
      python3-pandas \
      python3-openpyxl \
      gnupg \
      curl; \
    curl -fsSL https://pgp.mongodb.com/server-7.0.asc | gpg -o /usr/share/keyrings/mongodb-server-7.0.gpg --dearmor; \
    echo "deb [ arch=amd64,arm64 signed-by=/usr/share/keyrings/mongodb-server-7.0.gpg ] https://repo.mongodb.org/apt/ubuntu jammy/mongodb-org/7.0 multiverse" | tee /etc/apt/sources.list.d/mongodb-org-7.0.list; \
    apt-get update; \
    apt-get install -y --no-install-recommends mongodb-mongosh; \
    apt-get clean; \
    rm -rf /var/lib/apt/lists/*

ARG BINARY=bin/gateway
COPY ${BINARY} /gateway
COPY configs/ /configs/

EXPOSE 8081
ENTRYPOINT ["/gateway"]
