FROM ghcr.io/netcracker/qubership-core-base:alpine-2.6.3@sha256:ec33616e334d1880c270985e5912217ee69619bf7444051c746b8b0e3f450b6c
LABEL maintainer="qubership"

USER root

RUN apk add --no-cache zip unzip jq postgresql wget python3 py3-pycryptodome kubectl

COPY --chown=10001:0 --chmod=755 validation.sh /validation.sh
COPY --chown=10001:0 --chmod=755 prepare-database.sh /prepare-database.sh

USER 10001:10001
ENTRYPOINT ["/validation.sh"]
