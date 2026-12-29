# lumadeck-hifi

A player service for a Raspberry Pi Zero that plays audio CDs and FLAC files. Sound comes from the Pi DAC.

The service owns the player, the drive, the music folder and `mpv`. Clients (CLI, desktop, phone, screen) talk to it through a small JSON line protocol. 

Status: early. The service and the CLI (`lumadeckctl`) are written and tested with fakes. They have not run on the real Pi yet.

Music files: put `.flac` files in `~/Music`, folders work as albums. The service lists them with their tags, counts plays, keeps one playlist and can delete songs and folders.

Docs: [API protocol](docs/protocol.md).

No license for now.
