# lumadeck-hifi

A CD player service for a Raspberry Pi Zero, written in Go. It plays audio CDs through a USB drive and a DAC, and it is controlled by other programs over a small JSON API. FLAC files come later.

This repo is the Pi side only: the player service, its API and a command line client. Desktop, phone and screen apps are separate projects that talk to the same API.

## Status

Early. Steps 1 to 4 of the plan are written and covered by tests (152 pass). Nothing has run on the real Pi yet, so the `mpv` and `cdparanoia` parts are untested against real hardware. The first Pi test is the next task.

## Why this exists

I wanted a hi-fi CD player that sits on a shelf, plays music without a PC, and can be controlled from a laptop, a phone or a small screen. The Pi Zero is cheap and quiet but weak: one ARMv6 core and 512 MB of RAM, and `mpv` with its disc cache already uses a good part of that. So the service has to be small and idle most of the time.

## Hardware

| Part | Notes |
|---|---|
| Raspberry Pi Zero (v1.3) | ARMv6, one core, 512 MB, Raspberry Pi OS (trixie), headless |
| CD drive | Pioneer DVR-TD11RS on USB |
| DAC | PCM5102A on the I2S pins, ALSA card `sndrpihifiberry` |
| Screen | ST7789 240x240 over SPI (separate project) |
| Network | USB Wi-Fi, slow (about 350 KB/s) and it drops sometimes |

## How it works

    clients (CLI, desktop, phone, screen)
            |  JSON lines over a Unix socket
            v
    lumadeckd  ->  mpv (playback)
               ->  cdparanoia (disc table), eject

- `lumadeckd` is the only program that touches `mpv` and the drive. It keeps the player state and pushes changes to every connected client. Clients only show state and send commands.
- Music keeps playing when all clients disconnect.
- `lumadeckctl` is the command line client. It runs on the Pi and can be called over SSH.
- Network clients (phone, desktop) are meant to go through SSH forwarding or a small gateway later. The service itself only listens on a local socket that only its owner can use.

### The API

One JSON object per line, on a connection that stays open.

    request: {"v":1,"id":"1","cmd":"player.play","args":{"track":3}}
    reply:   {"v":1,"id":"1","ok":true}
    event:   {"v":1,"event":"state","data":{...}}

- Commands: `hello`, `subscribe`, `player.state`, `player.play`, `player.pause`, `player.stop`, `player.next`, `player.prev`, `player.volume`, `player.shuffle`, `drive.eject`, `disc.get`, `disc.cover`, `disc.select`.
- Events: `state` (full snapshot), `position` (about once a second), `disc`.
- `ok: true` means the command was accepted, not that it finished. Track changes take a few seconds, so clients watch the `state` event.
- Every error has a stable code, for example `no_disc`, `busy`, `drive_lost`, `drive_not_answering`.
- New fields can be added in v1. A breaking change raises `v`.

The full contract is in [protocol.md](protocol.md). It is the source of truth, not the Go types, so a client in any language can be built from it.

### Drive handling

The drive once dropped off USB and came back as `/dev/sr1`, which broke playback. So:

- The drive is configured as a `/dev/disk/by-id/` link, never `/dev/sr0` or `/dev/sr1`. The config loader rejects those.
- Only the `drive` adapter knows the path. It is passed to `mpv`, `cdparanoia` and `eject` as an argument and never reaches the API.
- If the drive disappears during playback, the service stops, releases the device and reports `drive_lost`. The next `play` opens the path again.
- If the drive hangs and does not answer, the service reports `drive_not_answering` and asks for a replug.
- There is no retry loop and no USB reset.

## Project layout

    cmd/lumadeckd/               service entry point, wiring only
    cmd/lumadeckctl/             CLI entry point
    internal/domain/             player state machine, no I/O
    internal/app/                service, ports (Audio, Drive, VolumeStore), subscriptions
    internal/adapters/mpv/       starts mpv and talks to its IPC socket
    internal/adapters/drive/     device path, disc table, eject
    internal/adapters/filestate/ last volume in a JSON file
    internal/config/             config file
    internal/server/             socket and protocol handling
    internal/protocol/           wire types and encoding
    internal/client/             API client
    internal/cli/                CLI commands and output
    internal/e2e/                CLI against the real server with fake audio and drive (tests)

Dependencies point inward: `server` and `adapters` use `app`, `app` uses `domain`. `domain` and `protocol` import nothing from the project. The Go compiler blocks imports of `internal/` from other modules.

The code uses the standard library only. A new dependency needs a clear reason.

## Build and run

Needs Go 1.27 or newer on the PC. Build on the PC, never on the Pi.

    GOOS=linux GOARCH=arm GOARM=6 CGO_ENABLED=0 go build -ldflags "-s -w -X main.version=0.1.0" -o bin/lumadeckd ./cmd/lumadeckd
    GOOS=linux GOARCH=arm GOARM=6 CGO_ENABLED=0 go build -ldflags "-s -w" -o bin/lumadeckctl ./cmd/lumadeckctl
    scp bin/lumadeckd bin/lumadeckctl <user>@<pi>:~/

On the Pi, find the drive link with `ls -l /dev/disk/by-id/` and create `~/.config/lumadeck/player.json`:

    {"drive_device":"/dev/disk/by-id/usb-<your-drive>"}

`mpv`, `cdparanoia` and `eject` must be installed. Stop any other `mpv` that uses the DAC first. Then:

    ~/lumadeckd                  # in one session, stop with Ctrl+C
    ~/lumadeckctl status
    ~/lumadeckctl play
    ~/lumadeckctl volume 40
    ~/lumadeckctl watch

`lumadeckd` needs `XDG_RUNTIME_DIR` set, because the socket lives in `$XDG_RUNTIME_DIR/lumadeck/player.sock`.

### Config keys

| Key | Default | Meaning |
|---|---|---|
| `drive_device` | none, required | `/dev/disk/by-id/` link of the drive |
| `socket_path` | `$XDG_RUNTIME_DIR/lumadeck/player.sock` | API socket |
| `mpv_socket` | next to the API socket | `mpv` IPC socket |
| `mpv_binary` | `mpv` | `mpv` executable |
| `audio_device` | `alsa/plughw:CARD=sndrpihifiberry` | `mpv` audio device |
| `cache_bytes` | 20 MiB | `mpv` disc cache, lower it if RAM is tight |
| `max_connections` | 8 | open client connections |

Unknown keys are rejected. The last volume is stored in `~/.local/state/lumadeck/state.json`.

### CLI

`status`, `play [track]`, `pause`, `stop`, `next`, `prev`, `volume <0-100>`, `shuffle on|off`, `eject`, `disc`, `watch`.
Flags: `-socket`, `-json` (raw output), `-timeout`. Exit code 0 is ok, 1 is a service error or no service, 2 is wrong usage.

## Tests

    go test ./...
    go vet ./...
    gofmt -l .

Tests use hand-written fakes for `mpv` and the drive, including a fake `mpv` socket. The race detector is not used yet because it needs cgo, which is off on the dev PC.

## Roadmap

Each step is its own commit, with a stop for review.

1. Done: repo skeleton, module, readme.
2. Done: API contract in `protocol.md`.
3. Done: player service (state machine, `mpv` and drive adapters, socket server). Not run on the Pi.
4. Done: `lumadeckctl` and the Go client.
5. Next: first test on the Pi. Check sound, latency, RAM and CPU. Fix what the real `mpv` and `cdparanoia` show.
6. Disc table, track list and jumping to a track, checked on the real drive.
7. Metadata and cover: MusicBrainz lookup by disc table, Cover Art Archive, cache on the Pi. A failed lookup never blocks playback.
8. Eject, disc change, reconnect and the remaining error cases.

Later, not scheduled: disc insert detection (udev), FLAC library, a systemd service and a deploy script, shuffle at the end of a track, a network gateway with pairing for phone clients, ripping, CD-TEXT.

## Known limits

- A track change takes 5 to 7 seconds on the Pi. Clients should show a loading state. Commands during a change get `busy`, except pause.
- `mpv` reports a wrong total duration for a disc, so track lengths come from the disc table.
- The drive can hang in state D and cannot be killed. The service never waits on it in the control path.
- Sound can go silent while `mpv` looks fine (hardware fault). Software cannot detect it.
- The service does not notice a disc swap until the next fresh `play`.
- Shuffle only changes `next` and `prev`. At the end of a track `mpv` continues in order.
- Not yet measured on the Pi: RAM and CPU of the service, `cdparanoia -Q` time, position accuracy, the exact `mpv` IPC behavior.

## Contributing

Work in small steps, one commit per step, Conventional Commits, tests that check real behavior. Comments go above functions only, short and plain. Keep the Pi in mind: no polling, no unbounded queues, no extra processes.

## License

None yet. All rights reserved until one is added.
