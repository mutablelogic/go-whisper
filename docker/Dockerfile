# syntax=docker/dockerfile:1
#
# gowhisper on docker-cudaml's images: built on ml-dev and run on ml-rt, at
# the tag of the submodule, so it links the libraries it was tested with.
# ggml's backends are picked at runtime: CUDA, else Vulkan, else the best CPU
# variant. FFmpeg is built by go-media, with the codecs below.
#
#   ML_TAG  the base images' tag: <version>-<arch>, <version>-jetson-arm64, or latest

ARG ML_REGISTRY=ghcr.io/mutablelogic
ARG ML_TAG=latest

###############################################################################
# Build

FROM ${ML_REGISTRY}/ml-dev:${ML_TAG} AS build
ARG GO_VERSION
ARG TARGETARCH
RUN apt-get update \
 && apt-get install -y --no-install-recommends nasm \
      libfreetype-dev libmp3lame-dev libopus-dev libvorbis-dev libvpx-dev \
      libx264-dev libx265-dev libdav1d-dev libnuma-dev \
 && rm -rf /var/lib/apt/lists/*
ADD https://go.dev/dl/go${GO_VERSION}.linux-${TARGETARCH}.tar.gz /tmp/go.tar.gz
RUN tar -C /usr/local -xzf /tmp/go.tar.gz && rm /tmp/go.tar.gz
ENV PATH=/usr/local/go/bin:${PATH} GOTOOLCHAIN=local GOWORK=off
WORKDIR /src
# FFmpeg is installed with ggml in /opt/ggml, which ml-dev's pkg-config path has.
# Its Vulkan is left out, as Ubuntu 24.04's is older than FFmpeg 8.1 accepts.
# It's built before the source is copied, so it's only built again when
# go-media changes
COPY third_party/go-media third_party/go-media
RUN make -C third_party/go-media ffmpeg libfvad BUILD_DIR=/tmp/build PREFIX=/opt/ggml \
 && rm -rf /tmp/build
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ENV CGO_LDFLAGS_ALLOW="-(W|D).*"
# VERSION changes with each commit, and each RUN after its ARG is built
# again when it changes, so it's declared where it's used
ARG VERSION=dev
RUN go build -ldflags "-s -w -X github.com/mutablelogic/go-server/pkg/version.GitTag=${VERSION}" \
      -o /out/gowhisper ./cmd/gowhisper

###############################################################################
# Test, with the CPU backend: the tests download a tiny model, and those of
# remote services are skipped, without their keys

FROM build AS test
RUN go test -timeout 20m . ./cmd/... ./engine/... ./httpclient/... ./inference/... ./model/... ./schema/... ./sys/... ./task/... ./test/... ./voice/...

###############################################################################
# Runtime

FROM ${ML_REGISTRY}/ml-rt:${ML_TAG}
RUN apt-get update \
 && apt-get install -y --no-install-recommends \
      libfreetype6 libmp3lame0 libopus0 libvorbis0a libvorbisenc2 libvpx9 \
      libx264-164 libx265-199 libdav1d7 libnuma1 \
 && rm -rf /var/lib/apt/lists/*
COPY --from=build /out/gowhisper /usr/local/bin/gowhisper
# The data folder is $XDG_DATA_HOME/gowhisper: models are in its models
# folder, and tasks' records in its tasks folder
ENV XDG_DATA_HOME=/data \
    GOWHISPER_ADDR=:8081
VOLUME ["/data"]
EXPOSE 8081
STOPSIGNAL SIGTERM
ENTRYPOINT ["gowhisper"]
CMD ["run"]
