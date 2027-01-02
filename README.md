# lumadeck-hifi

A player service for a Raspberry Pi Zero that plays audio CDs and FLAC, MP3, WAV, Ogg, Opus, M4A and AAC files. Sound comes from the Pi DAC.

The service owns the player, the drive, the music folder and `mpv`. Clients (CLI, desktop, phone, screen) talk to it through a small JSON line protocol. 

Status: early. The service and the CLI (`lumadeckctl`) are written and tested with fakes. They have not run on the real Pi yet.

Music files: put `.flac`, `.mp3`, `.wav`, `.ogg`, `.opus`, `.m4a` or `.aac` files in `~/Music`, folders work as albums. The service lists them with their tags, counts plays, keeps one playlist and can list, rename, move and delete files and folders. It fetches timed lyrics from LRCLIB once per song and saves them as `.lrc` beside it, `lumadeckctl lyrics-all` fetches them for all songs.

Docs: [API protocol](docs/protocol.md).

## Install on the Pi

Builds on the PC and installs over SSH as services that start at boot, in the order player, screen, gateway. Needs Go, `ssh` and the other lumadeck repos in the folder beside this one. On Windows it also needs Git for Windows.

    make setup      # once: SSH key and start at boot
    make gateway    # or player, screen, all
    make            # menu

Without `make`, use `.\deploy gateway` on Windows or `sh scripts/deploy.sh gateway` on Linux. Another Pi: `make all TARGET=user@host`. A copy of a service you started by hand is stopped by the install.

`mpv` runs as its own service, `lumadeck-mpv`, so it is ready before the first play. It starts, stops and restarts with `lumadeckd`, which only connects to it.

No license for now.
