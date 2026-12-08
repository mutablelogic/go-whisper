# Running gowhisper with Docker

One image runs on any GPU: ggml's backend is picked at runtime, CUDA, else Vulkan, else the best CPU variant.

| Tag | Platforms |
|-----|-----------|
| `ghcr.io/mutablelogic/go-whisper:latest` | amd64, arm64: CUDA, Vulkan, CPU |
| `ghcr.io/mutablelogic/go-whisper:latest-jetson` | Jetson Orin on JetPack 6: CUDA |

`latest` is the newest release. Each version, prereleases included, is tagged by its version too, such as `0.1.0` and `0.1.0-jetson`.

[docker/compose.yaml](../docker/compose.yaml) has a service for each, picked with a profile:
`docker compose -f docker/compose.yaml --profile vulkan up -d`.

## Environment Variables

| Variable | Description | Default |
|----------|-------------|---------|
| `XDG_DATA_HOME` | The data folder is its `gowhisper` folder, with models and tasks | `/data` |
| `GOWHISPER_ADDR` | HTTP listen address | `:8081` |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | OpenTelemetry endpoint (optional) | |

## Running

```bash
# CPU
docker run --rm -p 8081:8081 -v gowhisper:/data ghcr.io/mutablelogic/go-whisper run
# NVIDIA (amd64, arm64 servers)
docker run --rm -p 8081:8081 --gpus all -v gowhisper:/data ghcr.io/mutablelogic/go-whisper run
# Intel, AMD and other Vulkan GPUs
docker run --rm -p 8081:8081 --device /dev/dri -v gowhisper:/data ghcr.io/mutablelogic/go-whisper run
# Jetson Orin on JetPack 6
docker run --rm -p 8081:8081 --runtime nvidia -v gowhisper:/data ghcr.io/mutablelogic/go-whisper:latest-jetson run
```

The log lists the backends loaded (`load_backend: loaded CUDA backend`) and the device used.

## Production Deployment

An example [Hashicorp Nomad](https://www.nomadproject.io/) job is in [etc/gowhisper.nomad.hcl](../etc/gowhisper.nomad.hcl):

```bash
# gowhisper.vars.hcl
dc             = ["dc1"]
data           = "/path/to/data"
docker_image   = "ghcr.io/mutablelogic/go-whisper:latest-jetson"
docker_runtime = "nvidia"
devices        = ["/dev/nvidia0", "/dev/nvidiactl", "/dev/nvidia-uvm"]

nomad job run -var-file=gowhisper.vars.hcl etc/gowhisper.nomad.hcl
```
