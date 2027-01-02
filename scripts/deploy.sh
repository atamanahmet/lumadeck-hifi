#!/bin/sh
set -eu

TARGET=${TARGET:-fox@192.168.1.106}
HIFI=$(cd "$(dirname "$0")/.." && pwd)
ROOT=${ROOT:-$(dirname "$HIFI")}

fail() {
    echo "error: $*" >&2
    exit 1
}

# Replaces the page inside the gateway with the app source.
copy_page() {
    src=$ROOT/lumadeck-app/src
    ui=$ROOT/lumadeck-gateway/internal/ui
    [ -f "$src/index.html" ] || fail "no app at $src"
    [ -f "$ui/ui.go" ] || fail "no gateway at $ui"
    rm -rf "$ui/page"
    cp -R "$src" "$ui/page"
}

# Tests and builds one repo, copies it to the Pi, checks the hashes and restarts the service.
# The old binaries stay when any step before the check fails.
install_service() {
    dir=$ROOT/$1
    unit=$2
    shift 2
    [ -d "$dir" ] || fail "no repo at $dir"

    echo "== $unit: test and build"
    (cd "$dir" && go test ./...)
    for name in "$@"; do
        rm -f "$dir/bin/$name"
        (cd "$dir" && GOOS=linux GOARCH=arm GOARM=6 CGO_ENABLED=0 go build -ldflags "-s -w" -o "bin/$name" "./cmd/$name")
    done
    sums=$(cd "$dir/bin" && sha256sum "$@" | sed 's/ \*/  /; s/$/.new/')

    echo "== $unit: copy to $TARGET"
    for name in "$@"; do
        scp -q "$dir/bin/$name" "$TARGET:$name.new"
    done
    scp -q "$dir/scripts/"*.service "$TARGET:"
    services=$(cd "$dir/scripts" && echo *.service)
    scp -q "$HIFI/scripts/boot/$unit.conf" "$TARGET:$unit.conf"

    {
        printf 'sums="%s"\n' "$sums"
        printf 'services="%s"\n' "$services"
        cat <<'REMOTE'
set -eu
unit=$1
shift
echo "$sums" | sha256sum -c --quiet
config=${XDG_CONFIG_HOME:-$HOME/.config}/lumadeck/player.json
if [ "$unit" = lumadeckd ] && [ -f "$config" ]; then
    device=$(sed -n 's/.*"drive_device"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' "$config")
    if [ -n "$device" ] && [ ! -e "$device" ]; then
        echo "error: drive_device in $config does not exist: $device" >&2
        echo "remove that line to use /dev/cdrom, or plug in that drive, then run again" >&2
        exit 1
    fi
fi
for name; do
    chmod +x "$name.new"
    mv -f "$name.new" "$name"
done
units=$HOME/.config/systemd/user
mkdir -p "$units/$unit.service.d"
for file in $services; do
    mv -f "$file" "$units/$file"
done
mv -f "$unit.conf" "$units/$unit.service.d/boot.conf"
systemctl --user daemon-reload
systemctl --user enable -q "$unit"
systemctl --user stop "$unit" || true
process=$(printf %.15s "$unit")
if pkill -u "$(id -u)" -x "$process"; then
    echo "stopped a $unit that was started by hand"
    n=0
    while pgrep -u "$(id -u)" -x "$process" >/dev/null; do
        n=$((n + 1))
        [ "$n" -le 10 ] || { echo "error: the old $unit does not stop" >&2; exit 1; }
        sleep 1
    done
fi
systemctl --user reset-failed "$unit" 2>/dev/null || true
systemctl --user start "$unit" || true
sleep 3
if ! systemctl --user is-active -q "$unit"; then
    journalctl --user -u "$unit" -n 15 --no-pager
    echo "error: $unit is not running" >&2
    exit 1
fi
for file in $services; do
    systemctl --user is-active -q "$file" || { echo "error: $file is not running" >&2; exit 1; }
    echo "ok: $file is running"
done
REMOTE
    } | ssh "$TARGET" sh -s -- "$unit" "$@"
}

# Makes SSH work without a password and lets services start at boot.
setup() {
    key=$HOME/.ssh/id_ed25519
    if [ ! -f "$key" ]; then
        mkdir -p "$HOME/.ssh"
        ssh-keygen -q -t ed25519 -N "" -f "$key"
    fi
    echo "== add the key to $TARGET"
    ssh "$TARGET" 'umask 077; mkdir -p .ssh; read -r key; grep -qF "$key" .ssh/authorized_keys 2>/dev/null || printf "\n%s\n" "$key" >> .ssh/authorized_keys' < "$key.pub"
    echo "== start services at boot"
    ssh -t "$TARGET" 'sudo loginctl enable-linger $USER'
}

# Installs all services in boot order. A failed one does not stop the others.
install_all() {
    failed=
    for name in player screen gateway; do
        sh "$0" "$name" || failed="$failed $name"
    done
    [ -z "$failed" ] || fail "failed:$failed"
}

menu() {
    printf '1) gateway (+ app)\n2) player\n3) screen\n4) all\n5) setup (first time)\nChoose: '
    read -r choice
    case $choice in
        1) run gateway ;;
        2) run player ;;
        3) run screen ;;
        4) run all ;;
        5) run setup ;;
        *) fail "no such choice" ;;
    esac
}

run() {
    case $1 in
        player) install_service lumadeck-hifi lumadeckd lumadeckd lumadeckctl ;;
        screen) install_service lumadeck-screen lumadeck-screen lumadeck-screen lumadeck-screenctl ;;
        gateway)
            copy_page
            install_service lumadeck-gateway lumadeck-gateway lumadeck-gateway
            ;;
        all) install_all ;;
        setup) setup ;;
        menu) menu ;;
        *) fail "use: deploy [player|screen|gateway|all|setup]" ;;
    esac
}

run "${1:-menu}"
