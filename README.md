# Immich Optimizer

[![Release](https://img.shields.io/github/v/release/miguelangel-nubla/immich-optimizer)](https://github.com/miguelangel-nubla/immich-optimizer/releases)
[![Docker](https://img.shields.io/badge/docker-ghcr.io-blue)](https://ghcr.io/miguelangel-nubla/immich-optimizer)
[![License](https://img.shields.io/github/license/miguelangel-nubla/immich-optimizer)](LICENSE)

Shrinks the photos and videos in your [Immich](https://immich.app/) library by converting them with tools you choose, for example to lossless JPEG XL. You decide what happens to each file type in one [tasks file](docs/tasks.md).

> Coming from `immich-upload-optimizer`? This project replaces it. See the [migration guide](docs/migration.md).

## Three ways to use it

| Mode | What it does | Use it for |
|---|---|---|
| [Proxy](docs/proxy.md) | sits in front of Immich and converts uploads on the way in | the web interface, the mobile app, `immich-go`, the CLI |
| [Watcher](docs/watcher.md) | watches a folder, converts and uploads what appears in it | importing folders of plain files in one step, without the Immich CLI or immich-go; phone backup through a sync tool |
| [Library](docs/library.md) | converts the assets already in Immich that you tag | shrinking an existing library, a photo at a time or all of it; together with proxy mode when phones back up to Immich |

The mode is set with `IO_MODE` and has no default. Modes can be combined: `IO_MODE=watcher,proxy`.

In every mode:

- **A failed conversion never uploads a broken or unconverted file.** In proxy and watcher mode the original is kept in the [undone folder](docs/undone.md); in library mode it simply stays in Immich.
- Every converted asset is tagged in Immich with a [marker](docs/marker.md) that records its original's checksum.
- Every operation on an asset is written to a persistent [audit log](docs/audit-log.md).

**Using the official Immich mobile app?** It works through the proxy without any setting: see [The mobile app](docs/proxy.md#the-mobile-app).

## Quick start

**New here? Follow the [quick start guide](docs/quickstart.md):** ten minutes, no background needed, and every photo you upload from then on is stored smaller without losing quality.

In short, it is one more service in your Immich `docker-compose.yml`, in front of Immich:

```yaml
services:
  immich-optimizer:
    image: ghcr.io/miguelangel-nubla/immich-optimizer:latest
    environment:
      - IO_MODE=proxy
      - IO_IMMICH_URL=http://immich-server:2283
    ports:
      - "2283:2283"
    volumes:
      - ./undone:/undone
    restart: unless-stopped
```

**On Linux, create the folder first:** `mkdir -p undone && sudo chown 1001 undone`. The optimizer does not start with a folder it cannot write to ([why](docs/docker.md#folders-and-ports)).

## Documentation

| | |
|---|---|
| [Quick start](docs/quickstart.md) | the recommended setup, step by step |
| [Proxy mode](docs/proxy.md) · [Watcher mode](docs/watcher.md) · [Library mode](docs/library.md) | setting up and understanding each mode |
| [How app sync works](docs/app-sync.md) | what the proxy does for the mobile app, in detail |
| [How library mode works](docs/library-details.md) | what library mode does to each asset, in detail |
| [Tasks](docs/tasks.md) | the tasks file, bundled profiles, motion photos, converting downloads back |
| [Configuration](docs/configuration.md) | every setting |
| [Undone folder](docs/undone.md) · [Audit log](docs/audit-log.md) · [Marker](docs/marker.md) | what the optimizer keeps and records |
| [Docker images](docs/docker.md) | tags, folders, graphics cards and custom images, health check, dev builds |
| [Migrating from immich-upload-optimizer](docs/migration.md) | |
| [Development](docs/development.md) | code layout, tests, contributing |

## Troubleshooting

- **Nothing happens, or an error at startup:** set `IO_LOG_LEVEL=debug` and read the container's log. It names the setting or the task that is wrong.
- **A file was not uploaded:** look for it in the [undone folder](docs/undone.md); its `metadata.json` holds the command that failed and its output.
- **Cannot reach Immich:** from the optimizer's container, `curl http://immich-server:2283/api/server/ping` must answer. At startup the optimizer waits until Immich does, and says so in its log.
- **"Immich … is too old":** the optimizer needs Immich 3.0 or later, and [library mode](docs/library.md) 3.2 or later. It reads Immich's version at startup and does not start with an older one. With an Immich newer than the release was tested with, it starts and says so in a warning. While it runs it asks again every five minutes, and stops with the same error if Immich was replaced by one that is too old.
- **Permission denied:** the container runs as user id `1001`. See [Folders and ports](docs/docker.md#folders-and-ports).

Found a bug? [Open an issue](https://github.com/miguelangel-nubla/immich-optimizer/issues).

## License and thanks

MIT, see [LICENSE](LICENSE). Built on [Immich](https://immich.app/), [JPEG XL](https://jpegxl.info/), [Caesium](https://saerasoft.com/caesium/), [HandBrake](https://handbrake.fr/), [libvips](https://www.libvips.org/), [FFmpeg](https://ffmpeg.org/) and [ExifTool](https://exiftool.org/).
