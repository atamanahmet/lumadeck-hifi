# Lumadeck player protocol, version 1

Status: draft for review. This document is the contract between the player service and every client (CLI, desktop, phone, screen app). Clients in any language build from this document, not from the Go code.
"Proposed" marks a value or choice the user has not confirmed. "Not tested" means exactly that.

## 1. Transport
- The protocol runs on any reliable byte stream. It does not care what carries it.
- v1: a Unix socket on the Pi, owner only (mode 0600). Proposed path: `$XDG_RUNTIME_DIR/lumadeck/player.sock`. Not tested.
- Remote clients reach the socket over SSH. The exact way (socket forward, or a command that bridges the socket to standard input and output) is not decided, and forwarding a Unix socket to a Windows client is not tested.
- There is no login on the socket. File permissions and SSH are the protection. Network clients later go through a separate gateway with pairing and auth. This protocol does not change for that.
- Several clients can connect at the same time. The server may limit the number of connections. That limit is a server setting, not part of the contract.

## 2. Framing
- UTF-8 text. One JSON object per line, ended by `\n`. No newline inside the object.
- Clients must accept lines up to 256 KiB (proposed, a cover is the largest message). The server refuses a line longer than its own limit with `bad_request` and closes the connection, because it cannot find the next line start.
- The connection stays open. Both sides may send at any time.

## 3. Message kinds
Every message has `v`, the protocol version (integer, here `1`).

Request, client to server:

    {"v":1,"id":"7","cmd":"player.play","args":{"track":3}}

- `id`: string chosen by the client, not empty, unique on that connection. `args` may be left out when empty.

Reply, server to client, one per request, with the same `id`:

    {"v":1,"id":"7","ok":true,"result":{}}
    {"v":1,"id":"7","ok":false,"error":{"code":"no_disc","message":"no disc in the drive"}}

Event, server to client, no `id`:

    {"v":1,"event":"state","data":{...}}

How to tell them apart: `event` present means event, else `id` present means reply.

Rules:
- `ok: true` means the command was accepted, not that it finished. Slow work (a track change takes 5 to 7 s) is reported by `state` events.
- `error.code` is stable and is what clients match on. `error.message` is English text for people and logs. Never match on it. `error.data` is optional.
- Receivers ignore unknown fields and unknown events. New optional fields can appear without a version change. A change that breaks old clients raises `v`.
- A request with a `v` the server does not support gets `unsupported_version`, with `data: {"supported":[1]}`.
- A line that is not valid JSON or lacks `v`, `id` or `cmd` gets `bad_request` with `"id":null`.
- Per connection, requests are handled in the order received and replies are sent in that order.

## 4. Data types
Times are integers in milliseconds. Track numbers are 1 based, as printed on a CD.

State, sent whole every time (so a client that missed events or just reconnected is correct after the next one):

    {
      "status": "stopped",
      "track": null,
      "position_ms": 0,
      "volume": 80,
      "shuffle": false,
      "drive": "ready",
      "disc_id": "…",
      "error": null
    }

| Field | Values |
|---|---|
| `status` | `stopped`, `loading`, `playing`, `paused` |
| `volume` | 0 to 100 |
| `shuffle` | `true` or `false` |
| `track` | current track number, or `null` |
| `position_ms` | position when the snapshot was made |
| `drive` | `ready`, `no_disc`, `reading` (TOC is being read), `lost`, `not_answering` |
| `disc_id` | opaque id of the disc, or `null`. It changes when the disc changes, so a client knows to call `disc.get` again |
| `error` | `null`, or `{code, message}` of the error that last stopped playback. Cleared when a track starts or the disc changes. `player.stop` does not clear it |

The device path of the drive is never part of the protocol.

Disc:

    {
      "disc_id": "…",
      "tracks": [{"number":1,"length_ms":251000,"title":"Track 1","artist":null}],
      "album": null,
      "metadata": "none",
      "candidates": [],
      "has_cover": false
    }

| Field | Values |
|---|---|
| `tracks[].length_ms` | from the disc TOC, never from `mpv` |
| `tracks[].title` | always set, `Track N` when no metadata |
| `tracks[].title`, `tracks[].artist` | from the selected release when it has the same number of tracks as the disc, otherwise `Track N` and `null` |
| `album` | `null`, or `{release, title, artist, year}` of the selected release. `year` may be `null` |
| `metadata` | `pending` (lookup running), `found`, `none` (no match, or lookup turned off), `failed` (lookup error, for example no network) |
| `candidates` | empty, or when more than one release matched: every match as `{release, title, artist, year}`, including the selected one |
| `has_cover` | `true` when a cover can be fetched with `disc.cover` |

## 5. Commands
| Command | Args | Result | Errors |
|---|---|---|---|
| `hello` | `{client:{name,version}}` | `{server:{name,version}, versions:[1]}` | |
| `subscribe` | `{topics:["state","position","disc"]}` | `{}` | `invalid_args` |
| `player.state` | | state | |
| `player.play` | `{track?}` | state | `no_disc`, `no_such_track`, `drive_lost`, `drive_not_answering`, `player_unavailable`, `busy` |
| `player.pause` | | state | |
| `player.stop` | | state | |
| `player.volume` | `{level}` 0 to 100 | state | `invalid_args`, `player_unavailable` |
| `player.shuffle` | `{enabled}` | state | `invalid_args` |
| `player.next` | | state | `no_disc`, `no_such_track`, `busy` |
| `player.prev` | | state | `no_disc`, `no_such_track`, `busy` |
| `drive.eject` | | `{}` | `drive_lost`, `drive_not_answering` |
| `disc.get` | | disc | `no_disc` |
| `disc.cover` | | `{mime, data}` (`data` is base64) | `no_disc`, `no_cover` |
| `disc.select` | `{release}` | disc | `no_disc`, `invalid_args` |

Meaning:
- `hello`: optional. Tells the client what the server speaks.
- `subscribe`: sets which topics this connection receives. Replaces the old set. Leaving `topics` out means all. An empty list means none. Right after the reply the server sends the current `state` (and `disc`) event if subscribed.
- `player.play` without `track`: resumes when paused, otherwise starts at track 1. With `track`: starts that track.
- `player.next` on the last track and `player.prev` on the first track return `no_such_track`. No wrap around. While stopped there is no current track: `player.next` starts track 1 and `player.prev` returns `no_such_track`.
- While `drive` is `reading`, `player.play`, `player.next` and `player.prev` return `busy`.
- Commands that do nothing because they are already true (`pause` while paused, `stop` while stopped) succeed.
- `busy`: while `status` is `loading`, only track changes are refused (`player.play` with a track, `player.next`, `player.prev`). Do not queue them. `player.pause`, `player.stop`, `player.volume`, `player.shuffle` and `drive.eject` are accepted. Not tested on the drive.
- `player.pause` while `loading`: the service remembers it, and when loading ends the status becomes `paused`, not `playing`. Not tested with `mpv`.
- `player.volume`: sets the level and succeeds when the level is already set. It is the `mpv` software volume, 0 to 100, no boost. The last level is remembered after a restart and used as the default (user). Where it is stored is not decided.
- `player.shuffle`: with shuffle on, `player.next` picks a random track that was not played yet, and `player.prev` goes back through the tracks already played. When every track was played, `player.next` returns `no_such_track`. Turning shuffle off keeps the current track and continues in order from it. Proposed, not decided.
- `drive.eject`: stops playback first. Afterwards `drive` becomes `no_disc`.
- `disc.select`: picks another release from `candidates`. The service uses the first match until a client selects one, and remembers the choice for this disc. The reply is the disc right after the change: `has_cover` is `false` until the cover of the new release is loaded, and a `disc` event follows. `invalid_args` when `release` is missing or not in `candidates`.
- `disc.cover`: the cover is sent only on request, never in events. `mime` comes from the image bytes. A cover that is too big counts as no cover. The limit is a server setting (150 KiB now, so the base64 reply stays under the 256 KiB line limit).
- Metadata never blocks playback. A `disc` event is sent when the lookup ends and again when the cover is loaded. The service does not retry a failed lookup until the disc changes.

## 6. Events
| Event | Sent when | Data |
|---|---|---|
| `state` | anything in the state changes except the position | state |
| `position` | at a limited rate while playing, about once a second | `{track, position_ms}` |
| `disc` | the disc, its tracks or its metadata changed | disc |

- Topics for `subscribe` are the event names.
- Position events are rate limited because Wi-Fi is slow (about 350 KB/s). A client may interpolate between them.
- A slow client is not disconnected for being slow. For each connection the server keeps only the newest `state`, `position` and `disc`. A newer one replaces an older one that was not sent yet. This is safe because `state` and `disc` are full snapshots. Replies are never dropped. Memory per client stays bounded.
- A connection that cannot be written to for a long time is closed. The client reconnects and subscribes again.

## 7. Errors
| Code | Meaning |
|---|---|
| `bad_request` | invalid JSON, missing field, line too long |
| `unsupported_version` | `v` not supported |
| `unknown_command` | no such `cmd` |
| `invalid_args` | wrong or missing args |
| `busy` | loading, try again after the state changes |
| `no_disc` | no disc in the drive |
| `no_such_track` | track number outside the disc |
| `drive_lost` | the drive is gone. Playback stopped and the device was released. Playing again opens it again |
| `drive_not_answering` | the drive does not answer. The user should replug it |
| `player_unavailable` | the service cannot reach `mpv` |
| `no_cover` | no cover for this disc |
| `internal` | a bug. The message helps the log, not the client |

There is no automatic retry and no USB reset anywhere in the service. After `drive_lost` the client decides when to try `player.play` again.

## 8. Connection life
- Clients reconnect themselves, with growing waits, because Wi-Fi drops. Music keeps playing while no client is connected.
- After a reconnect, a client sends `subscribe` and gets the full `state` again. It needs no other recovery step.
- When a client closes, nothing stops. Playback goes on.
- Insert of a disc does not start playback. The service reports `drive`, `disc_id` and `disc`, and waits for `player.play`.
- How the service notices a disc change is not part of the protocol. In the first version it reads the disc when playback starts from stopped.
- When there is no disc, the `disc` event carries `disc_id: null` and an empty `tracks` list.

## 9. Example session

    -> {"v":1,"id":"1","cmd":"subscribe"}
    <- {"v":1,"id":"1","ok":true,"result":{}}
    <- {"v":1,"event":"state","data":{"status":"stopped","track":null,"position_ms":0,"volume":80,"shuffle":false,"drive":"ready","disc_id":"d41d","error":null}}
    -> {"v":1,"id":"2","cmd":"player.play","args":{"track":3}}
    <- {"v":1,"id":"2","ok":true,"result":{"status":"loading","track":3,"position_ms":0,"volume":80,"shuffle":false,"drive":"ready","disc_id":"d41d","error":null}}
    <- {"v":1,"event":"state","data":{"status":"playing","track":3,"position_ms":0,"volume":80,"shuffle":false,"drive":"ready","disc_id":"d41d","error":null}}
    <- {"v":1,"event":"position","data":{"track":3,"position_ms":1000}}
    -> {"v":1,"id":"3","cmd":"player.next"}
    <- {"v":1,"id":"3","ok":false,"error":{"code":"busy","message":"track change in progress"}}

## 10. Not decided
- Socket path and how remote clients reach it.
- The maximum line size clients must accept (256 KiB proposed). The connection limit, the cover size limit, the position rate and the write timeout are server settings, not contract.
- `busy` rules for `player.stop` and `drive.eject` while loading.
- Seek and repeat. Not in v1.
- Volume: where the last level is stored.
- Shuffle: the exact rules above, and the gap between tracks (see the handoff).
- Files and FLAC library commands. They come later as new commands in the same version.
