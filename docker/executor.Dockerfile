# syntax=docker/dockerfile:1
#
# Executor image. The default entrypoint is the shared executor; the embedded
# executor-manager binary is used by the per-task worker deployment and needs a
# Docker socket, which the executor/worker containers never receive.
ARG GOPROXY=https://goproxy.cn|https://proxy.golang.org|direct

FROM golang:1.26-alpine AS build
ARG GOPROXY
WORKDIR /src
COPY backend/ ./
RUN GOPROXY="${GOPROXY}" CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/executor ./cmd/executor && \
    GOPROXY="${GOPROXY}" CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/executor-manager ./cmd/executor-manager && \
    GOPROXY="${GOPROXY}" CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/docker-updater ./cmd/docker-updater

FROM alpine:3.24
RUN apk add --no-cache \
        ca-certificates \
        bash \
        curl \
        git \
        python3 \
        py3-pip \
        nmap \
        bind-tools \
        netcat-openbsd \
        jq \
        unzip \
        tzdata \
        docker-cli \
    && python3 -m pip install --no-cache-dir --break-system-packages --root-user-action=ignore \
        "sqlmap==1.10.10" \
    && rm -rf /root/.cache/pip
COPY --from=build /out/executor /out/executor-manager /out/docker-updater /usr/local/bin/
RUN mkdir -p /work/.home && chmod 0777 /work /work/.home
ENV HEPHAESTUS_EXECUTOR_ADDR=:9099 \
    HEPHAESTUS_EXECUTOR_ROOT=/work \
    HOME=/work/.home \
    TMPDIR=/tmp \
    PYTHONUNBUFFERED=1 \
    PIP_BREAK_SYSTEM_PACKAGES=1 \
    PIP_NO_INPUT=1
EXPOSE 9099
ENTRYPOINT ["/usr/local/bin/executor"]
