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

The player plays from one of two sources: the CD, or music files in its music folder. A song `path` is relative to the music folder with `/` between parts, for example `Test Album/01 Test Song.flac`.

State, sent whole every time (so a client that missed events or just reconnected is correct after the next one):

    {
      "status": "stopped",
      "track": null,
      "position_ms": 0,
      "volume": 80,
      "volume_max": 100,
      "shuffle": false,
      "drive": "ready",
      "disc_id": "…",
      "error": null,
      "source": "cd",
      "path": null,
      "song": null
    }

| Field | Values |
|---|---|
| `status` | `stopped`, `loading`, `playing`, `paused` |
| `volume` | 0 to 100 |
| `volume_max` | 1 to 100, the highest level that may be set |
| `shuffle` | `true` or `false` |
| `source` | `cd` or `files`. It is `cd` whenever `status` is `stopped` |
| `path` | the file that is loading, playing or paused, or `null` |
| `song` | with `path`: `{title, artist, album, length_ms}` of that file, `artist`, `album` and `length_ms` may be `null`. When the library has no length for the file, `length_ms` is `null` until the audio player has read it, then a new `state` is sent. Else `null` |
| `track` | current CD track number, or `null`. Always `null` with `source` `files` |
| `position_ms` | position when the snapshot was made |
| `drive` | `ready`, `no_disc`, `reading` (TOC is being read), `lost`, `not_answering` |
| `disc_id` | opaque id of the disc, or `null`. It changes when the disc changes, so a client knows to call `disc.get` again |
| `error` | `null`, or `{code, message}` of the error that last stopped playback. Cleared when a track or a song starts or the disc changes. `player.stop` does not clear it |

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

Song:

    {"path":"Test Album/01 Test Song.flac","title":"Test Song","artist":"Test Artist","album":"Test Album","genres":["Test Genre"],"year":2001,"number":1,"length_ms":284000,"plays":0,"added":1767000000000}

| Field | Values |
|---|---|
| `title` | from the `TITLE` tag, else the file name without the ending |
| `artist`, `album` | from the `ARTIST` and `ALBUM` tags, else `null` |
| `genres` | every `GENRE` tag, at most 8, empty when there is none. After a `library` event with a new `revision`, build the genre list again |
| `year` | first four digits of the `DATE` tag, else `null` |
| `number` | leading digits of the `TRACKNUMBER` tag, else `null` |
| `length_ms` | from the FLAC header or the MP3 frames, `null` when the file does not say or is neither |
| `plays` | times played, see Play counts |
| `added` | when the file was created on the player, or its last change when the system cannot tell, in milliseconds since 1970 |

Music folder:
- Only files ending in `.flac`, `.mp3`, `.wav`, `.ogg`, `.opus`, `.m4a` or `.aac` (any letter case) are songs, at any depth. Tags and length are read from FLAC and MP3 (ID3v2, else ID3v1) only, so any other song has its file name as title and no artist, album, genre, year, number or length. An MP3 with no tags or a broken one is listed the same way. Files and folders whose name starts with `.` are skipped, so are files with a broken FLAC header and names that are not UTF-8. A tag longer than 1 KiB is ignored.
- Symbolic links inside the folder are not followed. A path is accepted only when it is a song of the library, so no path can leave the music folder.
- The service watches the folder and reads new or changed files after it has been quiet for a few seconds. No restart or rescan command is needed. Until the first scan ends, the library can be empty, and a `library` event follows.
- Sorting, searching and album grouping are the client's job.

Play counts: a song counts once per start, when half of it or 4 minutes were heard, whichever comes first. Paused time does not count. Counts survive restarts and rescans. They belong to the path, so a renamed or moved file starts at 0.

Playlist: there is one, kept as `Saved.m3u` in the music folder, one path per line. It holds at most 500 paths, and less when the paths are very long (200 KiB as JSON), so it always fits one line and one `library.play`. A path stays in the list when its file is gone, unless `library.delete` removed it. `library.rename` changes the paths in the list. Clients hide paths that are not in the library. `#EXT` lines of a file edited by hand are dropped at the next change, and a hand edit sends no event.

## 5. Commands
| Command | Args | Result | Errors |
|---|---|---|---|
| `hello` | `{client:{name,version}}` | `{server:{name,version}, versions:[1]}` | |
| `subscribe` | `{topics:["state","position","disc","library"]}` | `{}` | `invalid_args` |
| `player.state` | | state | |
| `player.play` | `{track?}` | state | `no_disc`, `no_such_track`, `drive_lost`, `drive_not_answering`, `player_unavailable`, `busy` |
| `player.pause` | | state | |
| `player.stop` | | state | |
| `player.seek` | `{position_ms}` | state | `invalid_args`, `not_seekable`, `busy` |
| `player.volume` | `{level}` 0 to 100 | state | `invalid_args`, `player_unavailable` |
| `player.volume_max` | `{max}` 1 to 100 | state | `invalid_args`, `player_unavailable` |
| `player.volume_range` | `{}` or `{min_db, max_db}` | `{min_db, max_db}` | `invalid_args`, `player_unavailable` |
| `player.shuffle` | `{enabled}` | state | `invalid_args` |
| `player.next` | | state | `no_disc`, `no_such_track`, `busy` |
| `player.prev` | | state | `no_disc`, `no_such_track`, `busy` |
| `drive.eject` | | `{}` | `drive_lost`, `drive_not_answering` |
| `disc.get` | | disc | `no_disc` |
| `disc.cover` | | `{mime, data}` (`data` is base64) | `no_disc`, `no_cover` |
| `disc.select` | `{release}` | disc | `no_disc`, `invalid_args` |
| `library.songs` | `{offset?}` | `{songs, total, revision}` | `invalid_args` |
| `library.play` | `{paths, index?}` | state | `invalid_args`, `no_such_file`, `player_unavailable`, `busy` |
| `library.delete` | `{paths}` | `{}` | `invalid_args`, `no_such_file` |
| `library.rename` | `{path, name}` | `{}` | `invalid_args`, `no_such_file`, `name_taken` |
| `library.files` | `{folder?, offset?}` | `{entries, total}` | `invalid_args`, `no_such_file` |
| `library.move` | `{paths, to}` | `{}` | `invalid_args`, `no_such_file`, `name_taken` |
| `library.mkdir` | `{path}` | `{}` | `invalid_args`, `no_such_file`, `name_taken` |
| `art.search` | `{query, kind}` | `{releases}` | `invalid_args`, `no_network`, `service_busy` |
| `art.preview` | `{release, id}` | `{mime, data}` | `invalid_args`, `no_such_file`, `no_network` |
| `art.download` | `{folder, kind, release, id}` | `{}` | `invalid_args`, `no_such_file`, `no_network` |
| `lyrics.get` | `{path}` | `{lines}` | `no_such_file`, `no_network`, `service_busy` |
| `lyrics.shift` | `{path, ms}` | `{lines, shift_ms}` | `invalid_args`, `no_such_file` |
| `playlist.get` | | `{paths}` | |
| `playlist.add` | `{paths}` | `{paths}` | `invalid_args`, `no_such_file`, `playlist_full` |
| `playlist.remove` | `{paths}` | `{paths}` | `invalid_args` |

Meaning:
- `hello`: optional. Tells the client what the server speaks.
- `subscribe`: sets which topics this connection receives. Replaces the old set. Leaving `topics` out means all. An empty list means none. Unknown topic names are ignored, so a newer client still gets the events an older server has. Right after the reply the server sends the current `state`, `disc` and `library` events that are subscribed.
- `player.play` without `track`: resumes when paused (CD or file), does nothing when playing, otherwise starts the CD at track 1. With `track`: starts that CD track and ends file playback. When it fails, file playback goes on.
- `player.next` on the last track or song and `player.prev` on the first return `no_such_track`. No wrap around. While stopped there is no current track: `player.next` starts CD track 1 and `player.prev` returns `no_such_track`.
- While `drive` is `reading`, `player.play`, `player.next` and `player.prev` return `busy` for the CD. File playback does not depend on the drive.
- Commands that do nothing because they are already true (`pause` while paused, `stop` while stopped) succeed.
- `busy`: while `status` is `loading`, only track changes are refused (`player.play` with a track, `player.next`, `player.prev`). Do not queue them. `library.play` is refused too. `player.pause`, `player.stop`, `player.volume`, `player.shuffle` and `drive.eject` are accepted. Not tested on the drive.
- `player.pause` while `loading`: the service remembers it, and when loading ends the status becomes `paused`, not `playing`. Not tested with `mpv`.
- `player.seek`: files only, moves to `position_ms` of the current song, playing or paused. A position past the end ends the song. Clients send it when the user lets go of the bar, not while dragging. A `position` event follows.
- `player.volume_range`: without args it reads, with both it sets. `min_db` (default -60) and `max_db` (default 0) are whole numbers from -750 to 0, in dB below full output, `min_db` below `max_db`. Applies to what plays and is kept after a restart. No event follows.
- `player.volume_max`: the highest level `player.volume` may set, 100 until changed and kept after a restart. A higher level asked for gives `max`. A louder volume comes down at once. A gateway must allow it only to admins.
- `player.volume`: sets the level and succeeds when the level is already set. It is a software volume, 0 to 100, no boost. Equal steps sound equal: 1 plays at `min_db` and 100 at `max_db` of `player.volume_range`, 0 is silent. The last level is remembered after a restart and used as the default (user). Where it is stored is not decided.
- `player.shuffle`: with shuffle on, `player.next` picks a random track that was not played yet, and `player.prev` goes back through the tracks already played. When every track was played, `player.next` returns `no_such_track`. Turning shuffle off keeps the current track and continues in order from it. Proposed, not decided.
- `drive.eject`: stops CD playback first. File playback goes on. Afterwards `drive` becomes `no_disc`. A disc change or a drive error does not stop file playback either.
- `disc.select`: picks another release from `candidates`. The service uses the first match until a client selects one, and remembers the choice for this disc. The reply is the disc right after the change: `has_cover` is `false` until the cover of the new release is loaded, and a `disc` event follows. `invalid_args` when `release` is missing or not in `candidates`.
- `disc.cover`: the cover is sent only on request, never in events. `mime` comes from the image bytes. A cover that is too big counts as no cover. The limit is a server setting (150 KiB now, so the base64 reply stays under the 256 KiB line limit).
- Metadata never blocks playback. A `disc` event is sent when the lookup ends and again when the cover is loaded. The service does not retry a failed lookup until the disc changes.
- `library.songs`: songs in a fixed order (folder by folder, clients sort as they like), starting at `offset` (0 when left out), as many as fit well under the line limit. `total` is the number of songs. An `offset` at or past `total` gives an empty list. The client asks again until it has `total`, and starts over when `revision` differs. Compare `revision` only for equality.
- `library.play`: plays `paths` in the order given (1 to 500, repeats allowed), starting at `paths[index]` (0 based, 0 when left out), and stops after the last one. If any path is not a song, `no_such_file` is returned and nothing changes. `player.pause`, `player.stop`, `player.next`, `player.prev`, `player.volume` and `player.shuffle` work on these songs as on a disc. If a file cannot be played when its turn comes, playback stops and `state.error` says why. No gapless playback.
- `library.delete`: removes 1 to 500 paths from the SD card. A path is any file, or a folder, which goes with everything in it. The music folder itself, `Saved.m3u`, hidden names and symbolic links are refused. The `.lrc` of a deleted song goes with it. If any path is refused, `no_such_file` is returned and nothing is removed. There is no undo. Playback stops when the current file is deleted, other deleted files leave the queue. Deleted songs also leave the playlist and lose their play counts. A `library` event follows when the song list changes, so not after only a picture is deleted.
- `library.rename`: gives the file or folder `path` the new last part `name`, for a file with its ending. `name` is at most 255 bytes, printable, with no `/` or `\` and no leading dot, else `invalid_args`. The music folder itself, `Saved.m3u`, hidden names and symbolic links are `no_such_file`. The `.lrc` of a renamed or moved song goes with it. If anything beside it has that name, `name_taken`. Nothing is merged or replaced. Playback goes on. The queue, the playlist and the play counts follow the new path, and a `library` event follows.
- `library.files`: one folder of the music folder, `folder` empty or left out is the music folder itself. Each entry is `{name, dir, size}`, `size` in bytes, 0 for a folder. Every file is listed, also those that are not songs, but not hidden names, symbolic links, `Saved.m3u` or the `.lrc` of a listed song. `total` counts all entries, ask again with `offset` when fewer came.
- `library.move`: moves 1 to 500 files or folders into the folder `to`, empty is the music folder. Nothing moves unless every one can, nothing is replaced. A folder into itself is `invalid_args`. Queue, playlist and play counts follow as for `library.rename`.
- `library.mkdir`: makes the folder `path`, its parent must exist.
- `art.search`: finds pictures on MusicBrainz and the Cover Art Archive. `query` is free text (artist and album, at most 200 bytes), `kind` is `cover` or `booklet`. Each release is `{id, title, format, country, date, label, images: [{id}]}`, unknown values are empty strings. Only releases with a picture of the kind (`Front` or `Booklet`), at most 8, images in the order of the archive. When time runs out the reply holds what was found.
- `art.preview`: the 250 px picture, `data` is base64.
- `art.download`: saves the 1200 px picture into `folder`, never replacing a file. A `cover` is `cover.jpg` when the folder has no `cover.jpg` or `cover.png`, else the first free `art-N.jpg` from 2. A `booklet` page is the number after the highest `booklet-NN.jpg`. A booklet picture at least 1.8 times as wide as high is cut in the middle and saved as two, left first. `folder` follows the rules of `library.rename` for `path`. No event follows.
- `lyrics.get`: timed lyrics of the song `path`. Each line is `{ms, text}`, in time order, `ms` from the start of the song, `text` empty for a pause. `lines` is empty when there are none. The first call asks LRCLIB, takes the timed lyrics closest to the length of the song, at most 10 seconds off, and saves them as `.lrc` beside the song, later calls read the file. It blocks only its own connection, for about 20 seconds at most. With `metadata_lookup: false` only saved lyrics are given. Clients show the line of the `position` events and count the time between them themselves.
- `lyrics.shift`: moves all lines of the saved lyrics of `path`. `ms` is -10000 to 10000, positive shows them later, 0 undoes it. It is not added to an earlier shift. It is kept in the `.lrc` as its `[offset:]` tag. `lyrics.get` and `lyrics.shift` give `shift_ms`, which is already in the line times. A song without saved lyrics is `no_such_file`. A gateway must allow it only to admins.
- The `art` commands answer within about 30 seconds and hold up only their own connection. A client that sends one command at a time should give them their own connection. With `metadata_lookup: false` they answer `no_network`.
- Roles: the player has none, its socket trusts whoever can open it. A gateway must allow `library.delete`, `library.rename`, `library.files`, `library.move`, `library.mkdir`, `art.download`, `art.search`, `art.preview`, `playlist.remove` and `anim.remove` only to admins, adding is for users. Clients ask the user to confirm before they send a delete.
- `playlist.add`: puts paths at the end and skips those already there. It adds all or none.
- `playlist.remove`: paths that are not in the list are ignored.

## 6. Events
| Event | Sent when | Data |
|---|---|---|
| `state` | anything in the state changes except the position | state |
| `position` | at a limited rate while playing, about once a second | `{track, position_ms, path}`. `track` is `null` for files, `path` is `null` for the CD |
| `disc` | the disc, its tracks or its metadata changed | disc |
| `library` | songs, the playlist or a play count changed | `{revision, playlist_revision, played}` |

- `library.revision` changes only when songs are added, removed or changed. Fetch the songs again then.
- `library.playlist_revision` changes when the playlist changes. Call `playlist.get` then.
- `library.played` is `null`, or `{path, plays}` of the song counted last. Update that one song. A count does not change `revision`, so a play never makes a client fetch the whole library.

- Topics for `subscribe` are the event names.
- Position events are rate limited because Wi-Fi is slow (about 350 KB/s). A client may interpolate between them.
- A slow client is not disconnected for being slow. For each connection the server keeps only the newest `state`, `position`, `disc` and `library`. A newer one replaces an older one that was not sent yet. This is safe because `state` and `disc` are full snapshots. Replies are never dropped. Memory per client stays bounded.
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
| `no_such_file` | the path is not a song of the library, or the file cannot be played |
| `name_taken` | the new name of `library.rename`, `library.move` or `library.mkdir` is already used |
| `no_network` | MusicBrainz or the Cover Art Archive cannot be reached |
| `service_busy` | MusicBrainz refused every try, try again later |
| `playlist_full` | the playlist limit is reached |
| `not_seekable` | no file is playing or paused, the CD cannot seek |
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
    <- {"v":1,"event":"state","data":{"status":"stopped","track":null,"position_ms":0,"volume":80,"volume_max":100,"shuffle":false,"drive":"ready","disc_id":"d41d","error":null,"source":"cd","path":null,"song":null}}
    -> {"v":1,"id":"2","cmd":"player.play","args":{"track":3}}
    <- {"v":1,"id":"2","ok":true,"result":{"status":"loading","track":3,"position_ms":0,"volume":80,"volume_max":100,"shuffle":false,"drive":"ready","disc_id":"d41d","error":null,"source":"cd","path":null,"song":null}}
    <- {"v":1,"event":"state","data":{"status":"playing","track":3,"position_ms":0,"volume":80,"volume_max":100,"shuffle":false,"drive":"ready","disc_id":"d41d","error":null,"source":"cd","path":null,"song":null}}
    <- {"v":1,"event":"position","data":{"track":3,"position_ms":1000,"path":null}}
    -> {"v":1,"id":"3","cmd":"player.next"}
    <- {"v":1,"id":"3","ok":false,"error":{"code":"busy","message":"track change in progress"}}

## 10. Not decided
- Socket path and how remote clients reach it.
- The maximum line size clients must accept (256 KiB probably). The connection limit, the cover size limit, the position rate and the write timeout are server settings, not contract.
- `busy` rules for `player.stop` and `drive.eject` while loading.
- Seek and repeat. Not in v1.
- Volume: where the last level is stored.
- Shuffle: the exact rules above, and the gap between tracks (see the handoff).
- Formats other than FLAC, MP3, WAV, Ogg, Opus, M4A and AAC.
