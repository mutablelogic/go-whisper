# Building

ggml, whisper.cpp and llama.cpp (for text to speech) are built by the [docker-cudaml](https://github.com/mutablelogic/docker-cudaml) submodule,
at the versions it pins, as shared libraries. FFmpeg is built by the go-media submodule. Both install to
`build/install`, and `gowhisper` links them from there.

## From Source

| Dependency | Mac/Homebrew | Debian/Ubuntu | Fedora |
|------------|--------------|---------------|--------|
| Build tools | `xcode-select --install && brew install cmake pkg-config nasm` | `sudo apt install build-essential git cmake pkg-config nasm curl` | `sudo dnf install make git cmake pkg-config nasm gcc-c++` |
| Go | `brew install go` | [Download from go.dev](https://go.dev/dl/) | `sudo dnf install golang` |
| CUDA toolkit (optional) | | [NVIDIA CUDA Toolkit](https://developer.nvidia.com/cuda-downloads) | [NVIDIA CUDA Toolkit](https://developer.nvidia.com/cuda-downloads) |
| Vulkan (optional) | | `sudo apt install libvulkan-dev glslc spirv-headers` | `sudo dnf install vulkan-loader-devel glslc spirv-headers-devel` |
| Codecs (optional) | `brew install lame opus libvorbis libvpx x264 x265 dav1d` | `sudo apt install libmp3lame-dev libopus-dev libvorbis-dev libvpx-dev libx264-dev libx265-dev libdav1d-dev libnuma-dev` | `sudo dnf install lame-devel opus-devel libvorbis-devel libvpx-devel x264-devel x265-devel dav1d-devel numactl-devel` |

FFmpeg's build needs `nasm` on x86_64.

- `make` builds the libraries once, then `build/gowhisper`. `make libs` and `make libffmpeg` rebuild them.
- **Linux:** CUDA is built if `nvcc` is found, and Vulkan if `glslc` and the Vulkan headers are. Backends
  are loaded at runtime, so one binary runs on CPU, CUDA or Vulkan.
- **macOS:** Metal is built in.
- Override with `GGML_CUDA=ON|OFF` or `GGML_VULKAN=ON|OFF`, for example `make libs GGML_CUDA=OFF`.
- `make test` runs the tests.
- `make docker-test` runs them in the image's build stage, as CI does, with the CPU backend.

## Docker Images

`make docker` builds `ghcr.io/mutablelogic/go-whisper` for this machine's architecture from
[docker/Dockerfile](../docker/Dockerfile), on docker-cudaml's `ml-dev` and `ml-rt` images. Set
`PLATFORM=jetson` for Jetson (JetPack 6), and `DOCKER_REGISTRY` to tag it for another registry.

## Client-Only Build

`make gowhisper-client` builds `build/gowhisper` without the server, which needs only Go and none of the libraries.
