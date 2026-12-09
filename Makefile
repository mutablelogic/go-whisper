# Paths to packages
DOCKER=$(shell which docker)
GIT=$(shell which git)
GO=$(shell which go)
CMAKE=$(shell which cmake)

# Set OS and Architecture
ARCH ?= $(shell arch | tr A-Z a-z | sed 's/x86_64/amd64/' | sed 's/i386/amd64/' | sed 's/armv7l/arm/' | sed 's/aarch64/arm64/')
OS ?= $(shell uname | tr A-Z a-z)
VERSION ?= $(shell git describe --tags --always | sed 's/^v//')

# Modules come from go.mod, not a go.work in a parent directory
GOWORK ?= off
export GOWORK

# Paths for building. ggml, whisper.cpp and llama.cpp are built by the
# docker-cudaml submodule, at the versions it pins, and FFmpeg by the
# go-media submodule, and all are installed to PREFIX. Set PREFIX to
# libraries installed elsewhere, such as /opt/ggml in the ml-dev image, to
# use them
BUILD_DIR ?= build
PREFIX ?= $(BUILD_DIR)/install
override PREFIX := $(abspath $(PREFIX))
CUDAML := third_party/docker-cudaml
export PKG_CONFIG_PATH := $(PREFIX)/lib/pkgconfig
LIBS_PC := $(PREFIX)/lib/pkgconfig/whisper.pc $(PREFIX)/lib/pkgconfig/mtmd.pc
FFMPEG_PC := $(PREFIX)/lib/pkgconfig/libavcodec.pc
LIBFVAD_PC := $(PREFIX)/lib/pkgconfig/libfvad.pc
# The libraries' targets, when they aren't installed. They're one graph, so
# the submodules are checked out once with -j
LIBS_DEP = $(if $(filter-out $(wildcard $(LIBS_PC)),$(LIBS_PC)),libs) \
	$(if $(and $(wildcard $(FFMPEG_PC)),$(wildcard $(LIBFVAD_PC))),,libffmpeg)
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
VERSION_PKG = github.com/mutablelogic/go-server/pkg/version
BUILD_LD_FLAGS += -X $(VERSION_PKG).GitTag=$(shell git describe --tags --always)
BUILD_LD_FLAGS += -X $(VERSION_PKG).GitBranch=$(shell git name-rev HEAD --name-only --always)
BUILD_FLAGS = -ldflags "-s -w $(BUILD_LD_FLAGS)"

# Test flags
TEST_FLAGS ?=

# Targets
all: gowhisper

#####################################################################
# BUILD

# Make gowhisper (includes server run command)
gowhisper: go-dep $(LIBS_DEP)
	@echo "Building gowhisper"
	@CGO_LDFLAGS_ALLOW="-(W|D).*" ${GO} build ${BUILD_FLAGS} -o ${BUILD_DIR}/gowhisper ./cmd/gowhisper

# Make gowhisper-client (no server run command)
gowhisper-client: go-dep
	@echo "Building gowhisper-client"
	@${GO} build ${BUILD_FLAGS} -tags client -o ${BUILD_DIR}/gowhisper ./cmd/gowhisper

#####################################################################
# LIBRARIES

# Build ggml, whisper.cpp and llama.cpp (with mtmd, for text to speech)
# with docker-cudaml, and install them to PREFIX.
# Backends are detected (CUDA, Vulkan; Metal on macOS) and loaded at
# runtime, and can be set with GGML_CUDA=ON|OFF, GGML_VULKAN=ON|OFF and so
# on. Build and install are separate makes, so -j never installs before the
# build has finished
libs: submodule
	@$(MAKE) -C $(CUDAML) ggml whisper llama PREFIX=$(PREFIX) BUILD_DIR=$(abspath $(BUILD_DIR))/cudaml
	@$(MAKE) -C $(CUDAML) install PREFIX=$(PREFIX) BUILD_DIR=$(abspath $(BUILD_DIR))/cudaml

# Build FFmpeg, and libfvad, which the segmenter detects speech with, and
# install them to PREFIX
libffmpeg: submodule
	@echo "Making ffmpeg and libfvad libraries => ${PREFIX}"
	@install -d $(BUILD_DIR) $(PREFIX)
	@BUILD_DIR=$(abspath $(BUILD_DIR)) PREFIX=$(PREFIX) $(MAKE) -C third_party/go-media ffmpeg libfvad

#####################################################################
# TEST

# Test the packages
test: go-dep $(LIBS_DEP)
	@echo "Running tests"
	@${GO} test ${TEST_FLAGS} . ./cmd/... ./engine/... ./httpclient/... ./inference/... ./model/... ./schema/... ./sys/... ./task/... ./test/... ./voice/...

#####################################################################
# DOCKER

# The gowhisper image is built on docker-cudaml's ml-dev and runs on its
# ml-rt, at the submodule's tag. PLATFORM is generic (amd64, arm64: CUDA,
# Vulkan, CPU) or jetson (arm64: CUDA on JetPack 6)
DOCKER_REGISTRY ?= ghcr.io/mutablelogic
DOCKER_BUILD_FLAGS ?=
ML_REGISTRY ?= ghcr.io/mutablelogic
PLATFORM ?= generic
ML_VERSION = $(patsubst v%,%,$(shell git -C $(CUDAML) describe --tags))
GO_VERSION = $(shell sed -n 's/^go //p' go.mod)
TAG_SUFFIX = $(if $(filter jetson,$(PLATFORM)),jetson-$(ARCH),$(ARCH))
DOCKER_IMAGE = $(DOCKER_REGISTRY)/go-whisper:$(VERSION)-$(TAG_SUFFIX)

DOCKER_BUILD = $(DOCKER) buildx build --platform linux/$(ARCH) $(DOCKER_BUILD_FLAGS) \
	  --build-arg ML_REGISTRY=$(ML_REGISTRY) \
	  --build-arg ML_TAG=$(ML_VERSION)-$(TAG_SUFFIX) \
	  --build-arg GO_VERSION=$(GO_VERSION) \
	  --build-arg VERSION=$(VERSION) \
	  -f docker/Dockerfile

# Build the image, and check gowhisper runs in it, with its libraries
docker: submodule docker-dep
	@echo "Build $(DOCKER_IMAGE)"
	@$(DOCKER_BUILD) --load -t $(DOCKER_IMAGE) .
	@$(DOCKER) run --rm $(DOCKER_IMAGE) --help > /dev/null

# Run the tests in the image's build stage
docker-test: submodule docker-dep
	@echo "Test in $(ML_REGISTRY)/ml-dev:$(ML_VERSION)-$(TAG_SUFFIX)"
	@$(DOCKER_BUILD) --progress plain --target test --output type=cacheonly .

docker-push: docker
	@$(DOCKER) push $(DOCKER_IMAGE)

#####################################################################
# THIRD PARTY DEPENDENCIES

.PHONY: all gowhisper gowhisper-client libs libffmpeg test docker docker-test docker-push submodule submodule-clean docker-dep cmake-dep git-dep go-dep go-tidy clean

# Submodule checkout, at the pinned commits
submodule: git-dep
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

# Check for cmake
cmake-dep:
	@test -f "${CMAKE}" && test -x "${CMAKE}"  || (echo "Missing cmake binary" && exit 1)

# Check for git
git-dep:
	@test -f "${GIT}" && test -x "${GIT}"  || (echo "Missing git binary" && exit 1)

# Check for go
go-dep:
	@test -f "${GO}" && test -x "${GO}"  || (echo "Missing go binary" && exit 1)

#####################################################################
# CLEAN

# go mod tidy
go-tidy: go-dep
	@echo Tidy
	@${GO} mod tidy

# Clean - only removes build artifacts, does NOT reset git or clean submodules
clean:
	@echo "Cleaning build artifacts"
	@rm -rf ${BUILD_DIR}
	@test -f third_party/go-media/Makefile && $(MAKE) -C third_party/go-media clean || true
