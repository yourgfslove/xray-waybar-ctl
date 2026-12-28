#!/usr/bin/env bash
# Ubuntu Desktop / Server amd64. Run as the login user, without sudo.
set -Eeuo pipefail
umask 077

revision=4775fa1ea51559e0bd68643473c6f83e06d2ac87
repo=https://github.com/yourgfslove/xray-waybar-ctl.git
base=$HOME/.local/share/xray-waybar
cfg=$HOME/.config/xray-waybar
cache=$HOME/.cache/xray-waybar
units=$HOME/.config/systemd/user
ctl=$HOME/.local/bin/xray-waybar-ctl
unit=xray-autoconnect.service
tun=xray-waybar-tun.service
tools=/usr/local/lib/xray-waybar
unset XRAY_WAYBAR_CONFIG

say() {
    if [[ -t 1 && -z ${NO_COLOR:-} ]]; then
        printf '\033[1;36m›\033[0m %s\n' "$*"
    else
        printf '› %s\n' "$*"
    fi
}
die() { printf 'Ошибка — %s\n' "$*" >&2; exit 1; }
usage() {
    cat <<'HELP'
Xray · VLESS / XHTTP · Ubuntu amd64

  ./install-xray-vless.sh            Установка и выбор сервера
  ./install-xray-vless.sh --repair   Обновление клиента с сохранением подписки и сервера
  ./install-xray-vless.sh --check    Проверка действующего туннеля и HTTPS

  ./install-xray-vless.sh --server             Закрепить один канал и включить Kill Switch
  ./install-xray-vless.sh --server --check     Проверить серверный туннель и защиту
  ./install-xray-vless.sh --server --enable    Включить тот же канал повторно
  ./install-xray-vless.sh --server --disable   Остановить VPN и разрешить прямой выход

Серверный режим работает без графической сессии. Порт SSH определяется
из SSH_CONNECTION или XRAY_SSH_PORT (по умолчанию 22).
Запускай от своего пользователя. Для новой установки понадобится sudo.
HELP
}

server_tools=/usr/local/lib/xray-waybar-server
server_unit=xray-waybar-server.service
guard_unit=xray-waybar-guard.service
if [[ ${1:-} == --server && $# == 2 ]]; then
    [[ -d $server_tools ]] || die "Серверный режим ещё не установлен."
    case $2 in
        --check)
            sudo "$server_tools/run" --check
            say "VPN и Kill Switch работают" ;;
        --enable)
            if [[ -n ${SSH_CONNECTION:-} || -n ${XRAY_SSH_PORT:-} ]]; then
                sudo "$server_tools/guard" refresh-ssh "${SSH_CONNECTION:-}" "${XRAY_SSH_PORT:-}"
            fi
            sudo systemctl enable "$guard_unit" "$server_unit"
            sudo systemctl restart "$guard_unit"
            sudo systemctl start "$server_unit"
            say "Закреплённый канал подключён" ;;
        --disable)
            sudo systemctl disable --now "$server_unit"
            sudo systemctl disable --now "$guard_unit"
            sudo "$server_tools/guard" remove
            say "VPN и Kill Switch выключены. Прямой выход разрешён." ;;
        *) die "Справка — $0 --help" ;;
    esac
    exit 0
fi
(( $# <= 1 )) || die "Справка — $0 --help"
case ${1:-} in
    --help|-h) usage; exit 0 ;;
    --check)
        if [[ ! -x $ctl || ! -x $base/run ]] || ! grep -q -- '--check' "$base/run"; then
            die "Сначала обнови установку через --repair."
        fi
        "$ctl" version
        "$base/run" --check || die "Проверь TUN, SOCKS и доступность HTTPS."
        say "TUN · SOCKS5 · HTTPS работают"
        exit 0 ;;
    --server) mode=server ;;
    --repair) mode=repair ;;
    '') mode=install ;;
    *) die "Справка — $0 --help" ;;
esac
(( EUID != 0 )) || die "Запусти без sudo."
# shellcheck source=/dev/null
source /etc/os-release
[[ $ID == ubuntu && $(dpkg --print-architecture) == amd64 ]] || die "Нужна Ubuntu amd64."
[[ -c /dev/net/tun ]] || die "Нет устройства /dev/net/tun."
extra_packages=()
if [[ $mode == server ]]; then
    dpkg --compare-versions "$VERSION_ID" ge 24.04 || die "Нужна Ubuntu Server 24.04 или новее."
    [[ -d /run/systemd/system ]] || die "Нужен systemd."
    [[ ! -d $server_tools ]] || die "Канал уже закреплён. Используй --server --enable."
    if systemctl is-active --quiet "$tun" || [[ -n $(ss -H -ltnu 'sport = :1080') ]]; then
        die "Сначала отключи действующий туннель и освободи порт 1080."
    fi
    say "Серверный режим · один канал · блокировка прямого выхода, включая IPv6"
    session=${SSH_CONNECTION:-}
    ssh_port=${session##* }
    say "Порт входящего SSH · ${ssh_port:-${XRAY_SSH_PORT:-22}}"
    if [[ -n $ssh_port && -n ${XRAY_SSH_PORT:-} && $ssh_port != "$XRAY_SSH_PORT" ]]; then
        say "Дополнительный порт SSH · $XRAY_SSH_PORT"
    fi
    say "Ответы других служб и транзитный трафик могут перестать работать."
    extra_packages=(nftables util-linux)
else
    [[ $VERSION_ID == 24.04 || $VERSION_ID == 24.10 ]] || die "Нужна Ubuntu Desktop 24.04 / 24.10."
    [[ ! -d $server_tools ]] || die "На этом хосте установлен отдельный серверный режим."
    systemctl --user show-environment >/dev/null || die "Запусти из пользовательской сессии systemd."
    extra_packages=(libcap2-bin polkitd)
fi
mkdir -p "$cache"
chmod 700 "$cache"
if [[ $mode != server ]]; then
    mkdir -p "$base" "$cfg" "$units" "$HOME/.local/bin"
    chmod 700 "$base" "$cfg"
fi
exec 9>"$cache/installer.lock"
flock -n 9 || die "Установка уже запущена."
if [[ $mode == repair ]]; then
    [[ -s $cfg/app.yaml && -s $cfg/selected && -x $ctl && -x $tools/xray &&
       -f $units/$unit && -x $base/run && -x $tools/tun2socks ]] ||
        die "Предыдущая установка не найдена."
else
    [[ -t 0 ]] || die "Для ввода подписки нужен терминал."
    say "Устанавливаю зависимости Ubuntu"
    sudo -v
    sudo apt-get update
    sudo apt-get install -y --no-install-recommends git ca-certificates curl unzip \
        golang-go python3 python3-yaml iproute2 "${extra_packages[@]}"
fi

tmp=$(mktemp -d)
files=("$ctl" "$base/run" "$cfg/app.yaml" "$cfg/selected" "$cfg/xray.json"
       "$cache/servers.json" "$cache/state.json" "$units/$unit")
rollback=0
was_active=0
replace() {
    local stage
    stage=$(mktemp "$2.new.XXXXXXXX") || return 1
    install -m "$3" "$1" "$stage" && mv -fT "$stage" "$2"
}
cleanup() {
    local rc=$? f
    trap - EXIT ERR
    set +e
    if (( rollback )); then
        say "Возвращаю пользовательские файлы из $backup"
        systemctl --user stop "$unit" 2>/dev/null
        for f in "${files[@]}"; do
            if [[ -f $backup/${f##*/} ]]; then
                cp -pT "$backup/${f##*/}" "$f" || echo "Не удалось восстановить $f" >&2
            else
                rm -f -- "$f"
            fi
        done
        systemctl --user daemon-reload
        if (( was_active )); then
            systemctl --user start "$unit" || echo "Не удалось запустить прежнее подключение." >&2
        fi
    fi
    rm -rf -- "$tmp"
    exit "$rc"
}
trap cleanup EXIT
trap 'echo "Установка прервана, строка $LINENO." >&2' ERR
trap 'exit 130' INT TERM HUP

# Use the pinned commit, including when a checkout has uncommitted changes.
say "Собираю xray-waybar-ctl · ${revision:0:8}"
src=$tmp/src
mkdir "$src"
checkout=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
if ! git -C "$checkout" cat-file -e "$revision^{commit}" 2>/dev/null; then
    checkout=$HOME/xray-waybar-ctl
fi
if ! git -C "$checkout" cat-file -e "$revision^{commit}" 2>/dev/null; then
    checkout=$tmp/repo
    git clone --quiet --no-checkout "$repo" "$checkout"
fi
git -C "$checkout" archive "$revision" | tar -xf - -C "$src"
assets=$src/configs/ubuntu
(
    cd "$src"
    export GOTOOLCHAIN=go1.26.2 CGO_ENABLED=0
    /usr/bin/go test -mod=readonly ./... >"$tmp/tests.log" || { cat "$tmp/tests.log"; exit 1; }
    /usr/bin/go build -mod=readonly -trimpath -ldflags="-X main.version=${revision:0:8}" \
        -o "$tmp/ctl" ./cmd/xray-waybar-ctl
    if [[ $mode == server ]]; then
        /usr/bin/go build -mod=readonly -trimpath -o "$tmp/pin" ./cmd/xray-server-pin
    fi
)

fetch_zip() {
    curl -fsSL --proto '=https' --proto-redir '=https' --retry 3 --retry-all-errors --max-time 180 --connect-timeout 20 "$1" -o "$tmp/$2.zip"
    echo "$3  $tmp/$2.zip" | sha256sum --quiet -c -
    unzip -p "$tmp/$2.zip" "$4" > "$tmp/$2"
    test -s "$tmp/$2"
    chmod 700 "$tmp/$2"
}
if [[ $mode != repair ]]; then
    say "Загружаю Xray и tun2socks и проверяю SHA-256"
    fetch_zip https://github.com/XTLS/Xray-core/releases/download/v26.12.22/Xray-linux-64.zip xray \
        70d9c5eaee8950b117c1a00ee118ae1e65d3bfd4217c7447a4b37b0cb9d7d34e xray
    fetch_zip https://github.com/xjasonlyu/tun2socks/releases/download/v2.7.0/tun2socks-linux-amd64.zip tun2socks \
        a612baa287a3b6de6221f74fd02b442a50888508227ecf51e1288a5ccbb77381 'tun2socks*'
elif [[ -s $cache/servers.json ]]; then
    cp "$cache/servers.json" "$tmp/servers.json"
fi

say "Проверяю подписку и резервные каналы"
/usr/bin/python3 -I "$assets/prepare.py" prepare "$tmp" "$mode"
staged_ctl() { XRAY_WAYBAR_CONFIG=$tmp/staging.yaml "$tmp/ctl" "$@"; }
staged_ctl update || die "Не удалось обновить подписку. Рабочие файлы сохранены."
/usr/bin/python3 -I "$assets/prepare.py" select "$tmp" "$mode"
if [[ $mode == server ]]; then
    "$tmp/pin" "$tmp"
    /bin/bash "$src/configs/ubuntu-server/install" "$tmp"
    exit 0
fi
IFS= read -r server < "$tmp/selected"
say "Проверяю сервер · $server"
staged_ctl test "$server" || die "Сервер не прошёл проверку. Рабочие файлы сохранены."

if [[ $mode == install ]]; then
    sudo -v
    login=$(id -un)
    [[ $login =~ ^[a-zA-Z0-9._-]+$ ]] || die "Проверь имя пользователя для polkit."
    cat > "$tmp/rule" <<RULE
polkit.addRule(function(action, subject) {
    if (subject.user === "$login" &&
        action.id === "org.freedesktop.systemd1.manage-units" &&
        action.lookup("unit") === "xray-waybar-tun.service" &&
        ["start","stop","restart"].indexOf(action.lookup("verb")) >= 0)
        return polkit.Result.YES;
});
RULE
fi
backup=$(mktemp -d "$base/backup-$(date +%Y%m%d-%H%M%S)-XXXXXXXX")
for f in "${files[@]}" "$HOME/.local/lib/xray-waybar-compat/xray" "$cache/xhttp-failover.json"; do
    if [[ -f $f ]]; then cp -p -- "$f" "$backup/"; fi
done
if [[ -f $HOME/install-xray-vless.sh ]]; then cp -p "$HOME/install-xray-vless.sh" "$backup/"; fi
say "Резервная копия · $backup"
if systemctl --user is-active --quiet "$unit"; then was_active=1; fi
rollback=1
if (( was_active )); then systemctl --user stop "$unit"; fi
if [[ $mode == install ]]; then
    [[ ! -e /sys/class/net/tun0 ]] || die "tun0 занят. Отключи другой VPN."
    [[ -z $(ss -H -ltn 'sport = :1080') ]] || die "Порт 1080 занят."
    sudo install -d -m755 "$tools"
    sudo install -m755 "$assets/routes" "$tmp/tun2socks" "$tools/"
    sudo install -m750 -g "$(id -gn)" "$tmp/xray" "$tools/xray"
    sudo setcap cap_net_admin+ep "$tools/xray"
    sudo install -m644 -b -S .previous "$assets/$tun" "/etc/systemd/system/$tun"
    sudo install -m644 -b -S .previous "$tmp/rule" /etc/polkit-1/rules.d/50-xray-waybar.rules
    sudo systemctl daemon-reload
    rm -f -- "$cache/state.json"
fi
replace "$tmp/ctl" "$ctl" 700
replace "$assets/run" "$base/run" 700
replace "$tmp/app.yaml" "$cfg/app.yaml" 600
replace "$tmp/selected" "$cfg/selected" 600
replace "$tmp/servers.json" "$cache/servers.json" 600
replace "$assets/$unit" "$units/$unit" 600
systemctl --user daemon-reload
if [[ $mode == install || $was_active == 1 ]]; then
    say "Подключаю VPN"
    systemctl --user start "$unit" || die "Нет подтверждения от $unit. Лог — journalctl --user -u $unit -n 40"
    "$base/run" --check || die "Нет ответа по HTTPS через VPN."
    if [[ $mode == install ]]; then systemctl --user enable "$unit"; fi
    say "VPN подключён · $server"
else
    say "Клиент обновлён. Отключённый VPN оставлен выключенным."
fi
rollback=0
say "Статус · $0 --check"
