# Paths to packages
DOCKER=$(shell which docker)
GIT=$(shell which git)
GO=$(shell which go)
CMAKE=$(shell which cmake)

# Set OS and Architecture
ARCH ?= $(shell arch | tr A-Z a-z | sed 's/x86_64/amd64/' | sed 's/i386/amd64/' | sed 's/armv7l/arm/' | sed 's/aarch64/arm64/')
OS ?= $(shell uname | tr A-Z a-z)
VERSION ?= $(shell git describe --tags --always | sed 's/^v//')

# Paths for building. ggml and whisper.cpp are built by the docker-cudaml
# submodule, at the versions it pins, and installed to PREFIX with FFmpeg
BUILD_DIR ?= build
PREFIX ?= $(abspath $(BUILD_DIR))/install
CUDAML := third_party/docker-cudaml
export PKG_CONFIG_PATH := $(PREFIX)/lib/pkgconfig
ifeq ($(OS),linux)
export CGO_LDFLAGS := $(CGO_LDFLAGS) -Wl,-rpath,$(PREFIX)/lib
endif

# Build flags
BUILD_MODULE := $(shell cat go.mod | head -1 | cut -d ' ' -f 2)
BUILD_LD_FLAGS += -X $(BUILD_MODULE)/pkg/version.GitSource=${BUILD_MODULE}
BUILD_LD_FLAGS += -X $(BUILD_MODULE)/pkg/version.GitTag=$(shell git describe --tags --always)
BUILD_LD_FLAGS += -X $(BUILD_MODULE)/pkg/version.GitBranch=$(shell git name-rev HEAD --name-only --always)
BUILD_LD_FLAGS += -X $(BUILD_MODULE)/pkg/version.GitHash=$(shell git rev-parse HEAD)
BUILD_LD_FLAGS += -X $(BUILD_MODULE)/pkg/version.GoBuildTime=$(shell date -u '+%Y-%m-%dT%H:%M:%SZ')
BUILD_FLAGS = -ldflags "-s -w $(BUILD_LD_FLAGS)" 

# Test flags
TEST_FLAGS ?=

# Default docker file is non-cuda
DOCKER_FILE := etc/Dockerfile.vulkan
DOCKER_SUFFIX := ""
DOCKER_REGISTRY ?= ghcr.io/mutablelogic

# Dockerfile for CUDA builds
ifeq ($(GGML_CUDA),1)
	DOCKER_FILE = etc/Dockerfile.cuda
	DOCKER_SUFFIX = -cuda
endif

# Docker
DOCKER_TAG := ${DOCKER_REGISTRY}/go-whisper${DOCKER_SUFFIX}-${OS}-${ARCH}:${VERSION}

# Targets
all: gowhisper

#####################################################################
# BUILD

# Make gowhisper (includes server run command)
gowhisper: $(PREFIX)/lib/pkgconfig/whisper.pc libffmpeg
	@echo "Building gowhisper"
	@CGO_LDFLAGS_ALLOW="-(W|D).*" ${GO} build ${BUILD_FLAGS} -o ${BUILD_DIR}/gowhisper ./cmd/gowhisper

# Make gowhisper-client (no server run command)
gowhisper-client: 
	@echo "Building gowhisper-client"
	@${GO} build ${BUILD_FLAGS} -tags client -o ${BUILD_DIR}/gowhisper ./cmd/gowhisper

#####################################################################
# LIBRARIES

# Build ggml and whisper.cpp with docker-cudaml, and install them to PREFIX.
# Backends are detected (CUDA, Vulkan; Metal on macOS) and can be set
# with GGML_CUDA=ON|OFF, GGML_VULKAN=ON|OFF and so on
libwhisper: submodule
	@$(MAKE) -C $(CUDAML) ggml whisper install PREFIX=$(PREFIX) BUILD_DIR=$(abspath $(BUILD_DIR))/cudaml

$(PREFIX)/lib/pkgconfig/whisper.pc:
	@$(MAKE) libwhisper

# make ffmpeg libraries, and libfvad, which the segmenter detects speech
# with, and install at ${PREFIX}
libffmpeg: mkdir submodule
	@echo "Making ffmpeg and libfvad libraries => ${PREFIX}"
	@BUILD_DIR=$(abspath ${BUILD_DIR}) PREFIX=${PREFIX} make -C third_party/go-media ffmpeg libfvad

#####################################################################
# TEST

# Test whisper
test: test-sys test-pkg

# Test whisper pkg bindings
test-pkg: $(PREFIX)/lib/pkgconfig/whisper.pc libffmpeg
	@echo "Running tests (pkg)"
	@${GO} test ${TEST_FLAGS} ./pkg/...

# Test whisper bindings
test-sys: $(PREFIX)/lib/pkgconfig/whisper.pc
	@echo "Running tests (sys) with ${PREFIX}/lib"
	@${GO} test ${TEST_FLAGS} ./sys/whisper/...

#####################################################################
# DOCKER

# Build docker container
docker: docker-dep submodule
	@echo build docker image: ${DOCKER_TAG} for ${OS}/${ARCH}
	@${DOCKER} build \
		--tag ${DOCKER_TAG} \
		--build-arg ARCH=${ARCH} \
		--build-arg OS=${OS} \
		--build-arg SOURCE=${BUILD_MODULE} \
		--build-arg VERSION=${VERSION} \
		--build-arg GGML_CUDA=${GGML_CUDA} \
		--build-arg GGML_VULKAN=${GGML_VULKAN} \
		-f ${DOCKER_FILE} .

# Push docker container
docker-push: docker-dep 
	@echo push docker image: ${DOCKER_TAG}
	@${DOCKER} push ${DOCKER_TAG}

#####################################################################
# THIRD PARTY DEPENDENCIES

# Update submodule to the latest version
submodule-update: git-dep
	@echo "Updating submodules"
	@${GIT} submodule foreach git pull origin master

# Submodule checkout
submodule: git-dep
	@echo "Checking out submodules"
	@${GIT} submodule update --init --recursive

# Submodule clean (ONLY cleans submodules, not main repo)
submodule-clean: git-dep
	@echo "Cleaning submodules only"
	@${GIT} submodule sync --recursive
	@${GIT} submodule update --init --force --recursive
	@${GIT} submodule foreach --recursive git clean -ffdx	

# Check for docker
docker-dep:
	@test -f "${DOCKER}" && test -x "${DOCKER}"  || (echo "Missing docker binary" && exit 1)

# Check for git
git-dep:
	@test -f "${GIT}" && test -x "${GIT}"  || (echo "Missing git binary" && exit 1)

# Check for go
go-dep:
	@test -f "${GO}" && test -x "${GO}"  || (echo "Missing go binary" && exit 1)

#####################################################################
# CLEAN

# Make build directory
mkdir:
	@echo Mkdir ${BUILD_DIR}
	@install -d ${BUILD_DIR}
	@echo Mkdir ${PREFIX}
	@install -d ${PREFIX}

# go mod tidy
go-tidy: go-dep
	@echo Tidy
	@${GO} mod tidy
	@${GO} clean -cache

# Clean - only removes build artifacts, does NOT reset git or clean submodules
clean:
	@echo "Cleaning build artifacts"
	@rm -rf ${BUILD_DIR}
	@${GO} clean -cache
	@test -f third_party/go-media/Makefile && make -C third_party/go-media clean || true
