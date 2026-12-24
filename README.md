# lumadeck-hifi

A player service for a Raspberry Pi Zero: CD now, FLAC files later. Sound comes from the Pi DAC.

The service owns the player, the drive and `mpv`. Clients (CLI, desktop, phone, screen) talk to it through a small JSON line protocol. 

Status: early. The service and the CLI (`lumadeckctl`) are written and tested with fakes. They have not run on the real Pi yet.

Docs: [project description, build and roadmap](docs/HANDOFF.md), [API protocol](docs/protocol.md).

No license for now.
