# xray-waybar-ctl

CLI на Go, который управляет `xray-core` и отдаёт статус кастомному модулю Waybar.
Без GUI, без Electron — `xray-waybar-ctl status` печатает одну строку JSON, всё остальное
прячется за `connect` / `disconnect` / `use-next`.

## Возможности

- Скачивает подписку (base64 → список `vless://` / `vmess://` / `trojan://`).
- Парсит VLESS+REALITY, TLS, WS, gRPC, XHTTP (включая имя `splithttp`).
- Параллельно URL-тестит серверы и выбирает живой с минимальной латентностью
  (или первый из заданного `priority`).
- Запускает xray-core как detached процесс с PID-файлом, ждёт открытия SOCKS5 порта.
- Печатает JSON для Waybar (`connected` / `disconnected` / `loading` / `error`).
- Команды переключения: `use <name>`, `use-next`, `use-prev`, `reconnect`, `toggle`.

## Быстрый старт на Ubuntu Desktop

Для Ubuntu 24.04 или 24.10 amd64 с пользовательской сессией systemd и
`/dev/net/tun` запусти из каталога проекта нужную команду.

```bash
./install-xray-vless.sh           # новая установка, ввод подписки и выбор сервера
./install-xray-vless.sh --repair  # обновить клиент с прежней подпиской и сервером
./install-xray-vless.sh --check   # проверить TUN, SOCKS5 и HTTPS
```

Для новой установки скрипт запросит sudo, проверит SHA-256 архивов Xray
и tun2socks и включит автозапуск при входе в GNOME. Через TUN идёт IPv4.
Локальные сети и IPv6 остаются на обычных маршрутах.
Сборка использует закреплённый коммит из локального клона или GitHub.

`--repair` проверяет выбранный сервер на отдельном порту, заменяет
пользовательские файлы и перезапускает активный VPN. Если запуск не удался,
скрипт восстанавливает эти файлы из `~/.local/share/xray-waybar/backup-*`.
Версии системных бинарников при ремонте остаются прежними.
Автозапуск проверяет HTTPS через SOCKS раз в минуту. После трёх неудачных
проверок подряд systemd перезапускает подключение.

```bash
systemctl --user status xray-autoconnect.service
systemctl --user disable --now xray-autoconnect.service
systemctl --user enable --now xray-autoconnect.service
```

## Ubuntu Server с одним каналом и Kill Switch

Для отдельной машины с Ubuntu Server 24.04 или новее на amd64 нужны
systemd, `/dev/net/tun`, права sudo и доступ к nftables. Графическая
сессия не нужна. Запускай от обычного пользователя. Если подключаешься
удалённо, держи открытой консоль провайдера и проверь вход во второй
сессии SSH перед закрытием первой.

```bash
curl -fsSL https://raw.githubusercontent.com/yourgfslove/xray-waybar-ctl/master/install-xray-vless.sh -o install-xray-vless.sh
bash install-xray-vless.sh --server
```

Введи ссылку на подписку и выбери профиль VLESS с XHTTP или TCP и
TLS или REALITY. Пока VPN ещё не включён, скрипт загружает зависимости,
получает подписку и проверяет каналы по отдельности. Самый быстрый
из откликнувшихся каналов должен пройти второй тест HTTPS. Если он
не проходит, проверяется следующий. Когда ни один канал не подходит,
установщик завершается до изменения маршрутов.

Сохраняется **один канал с фиксированным IPv4**. В рабочем конфиге нет
балансировки, резервного канала и прямого выхода. При перезагрузке
служба использует тот же конфиг. Повторный запуск `--server` не меняет
выбор. Если провайдер сменит адрес или отзовёт доступ, понадобится
вручную обновить конфигурацию VPN и правило для адреса в nftables.

### Какие соединения останутся доступны

- Исходящие IPv4 TCP и UDP самого сервера идут через `xwvpn0`. DNS
  тоже идёт через туннель. Для systemd-resolved на время работы TUN
  задаются DNS-серверы `1.1.1.1` и `9.9.9.9`.
- Прямой выход разрешён для процесса Xray к закреплённому IP и порту,
  ответов на входящий SSH, DHCP и служебных сообщений обнаружения
  соседей IPv6. Локальный обмен через loopback сохраняется.
  Остальной IPv6 блокируется.
- Порт SSH определяется по `SSH_CONNECTION`. Из локальной консоли
  по умолчанию используется 22. Если sshd слушает другой порт, укажи
  его явно, например `XRAY_SSH_PORT=2222 bash install-xray-vless.sh --server`.
  При запуске через SSH явный порт добавляется к текущему. Такое же
  правило действует для `--server --enable`. Скрипт не открывает
  входящие порты в существующем файрволе.
- Исключений для LAN и ответов других входящих служб нет. Режим
  рассчитан на сам сервер. На шлюзе, хосте Docker или веб-сервере
  правила могут оборвать транзитный трафик и входящие соединения.

### Проверка и восстановление

```bash
bash install-xray-vless.sh --server --check    # защита, маршрут, SOCKS и HTTPS
sudo journalctl -u xray-waybar-server.service -n 40
bash install-xray-vless.sh --server --disable  # снять защиту и разрешить прямой выход
bash install-xray-vless.sh --server --enable   # вернуть защиту и тот же канал
```

Если Xray или tun2socks завершается, systemd повторяет запуск через
15 секунд. Если канал зависает, монитор перезапускает службу после
трёх неудачных проверок HTTPS подряд с интервалом примерно в минуту.
При обрыве, перезапуске и обычном `systemctl stop xray-waybar-server`
Kill Switch остаётся включён. Для намеренного выхода в сеть напрямую
используй `--server --disable`. Закреплённый конфиг сохранится.

При загрузке служба `xray-waybar-guard` устанавливает таблицу
`inet xray_wb` до [настройки сети](https://systemd.io/NETWORK_ONLINE/).
Служба VPN повторно применяет правила после поднятия сети, поскольку
[systemd-networkd может удалить сторонние правила маршрутизации](https://manpages.ubuntu.com/manpages/noble/man5/networkd.conf.5.html).
Защита зависит от загруженной таблицы [nftables](https://manpages.ubuntu.com/manpages/noble/man8/nft.8.html).
Если её не удалось загрузить при старте или другой инструмент сбросил
весь файрвол, прямой выход возможен. Не выполняй `nft flush ruleset`
при работающей защите.

## Установка вручную

Нужно поставить:

- `xray-core` с поддержкой плоских настроек VLESS, VMess и Trojan (проверено на 26.12.22)
- `waybar` — куда выводится статус
- `walker` — dmenu-лаунчер для встроенного меню переключения серверов
  (`xray-waybar-ctl menu`)
- Go 1.26.2 или новее для сборки, включая автоматическую загрузку toolchain
- `tun2socks` — только если планируется `system_wide: true`

На Arch это всё в `pacman`/AUR (`yay -S xray waybar walker-bin tun2socks go`).
На Debian/Ubuntu/Fedora — штатный пакетный менеджер; `walker` и `tun2socks`
если в репах нет, берутся из релизов:
<https://github.com/abenz1267/walker>,
<https://github.com/xjasonlyu/tun2socks/releases>.

```sh
make install
```

`make install` кладёт бинарь в `~/.local/bin/xray-waybar-ctl` и пример конфига
в `~/.local/share/xray-waybar/app.yaml.example`. Убедись, что `~/.local/bin`
есть в `$PATH`.

### Что предполагает проект

- **systemd как init** — мониторинг и TUN-сайдкар поднимаются через
  systemd-юниты (user-session и system). Без systemd `make install-monitor`
  и `make install-system` не сработают; основной `connect/disconnect`
  будет работать, но без автореконнекта и без TUN.
- **logind на system D-Bus** — watchdog ловит `PrepareForSleep` от
  `org.freedesktop.login1` для tear-down/resume. На системах без logind
  (runit/OpenRC) suspend/resume в watchdog'е молча отключится, тики по
  таймеру остаются.
- **polkit + группа `wheel`** — нужны только для `system_wide: true`,
  чтобы юзер мог поднимать `xray-waybar-tun.service` без пароля
  (`configs/polkit/50-xray-waybar.rules`). На дистрибутивах, где
  административная группа называется иначе (`sudo` в Debian),
  отредактируй правило либо добавь себя в `wheel`:
  `sudo groupadd -f wheel && sudo usermod -aG wheel "$USER"`.
- **nerd-font на панели** — иконки в `internal/waybar` это
  нерд-глифы. Если у тебя нет нерд-шрифта, в Waybar будут квадратики
  — поставь любой nerd-font и пропиши его в `font-family` стиля
  модуля.
- **pacman-хук** (`configs/pacman/xray-waybar.hook`) реприменяет
  `cap_net_admin` на `/usr/bin/xray` после `pacman -Syu`. На не-Arch
  дистрибутивах хук не сработает — после обновления xray руками:
  `sudo setcap cap_net_admin+ep /usr/bin/xray`.

## Конфигурация

Скопируй пример и подставь свой URL подписки:

```sh
mkdir -p ~/.config/xray-waybar
cp ~/.local/share/xray-waybar/app.yaml.example ~/.config/xray-waybar/app.yaml
$EDITOR ~/.config/xray-waybar/app.yaml
```

Минимально нужен только `subscription_url`. Все остальные поля имеют разумные дефолты —
см. `configs/app.yaml.example`.

Если `routing_profile` не `proxy-all` / `direct` — один раз нужно скачать
geoip/geosite, иначе xray откажется стартовать:

```sh
xray-waybar-ctl update-geo
```

Дальше это делает таймер `xray-waybar-geo.timer` из `make install-monitor`.

## Использование

```sh
xray-waybar-ctl update      # подтянуть подписку в локальный кэш
xray-waybar-ctl list        # посмотреть, что в кэше
xray-waybar-ctl test        # таблица латентностей
xray-waybar-ctl test DE-2   # проверить один сервер без смены подключения
xray-waybar-ctl connect     # тест + автоматический выбор + запуск
xray-waybar-ctl use DE-2    # подключиться к конкретному серверу
xray-waybar-ctl status      # JSON для Waybar
```

### XHTTP

В ссылках `vless://` / `trojan://` поддерживаются `type=xhttp`, `path`, `host`,
`mode` и `extra` (JSON-объект, закодированный как URL-параметр).
В JSON-ссылках `vmess://` — `net: "xhttp"` и те же поля; `extra` может быть
объектом или строкой с JSON. Параметры `extra`, включая `xmux` и
`downloadSettings`, сохраняются в кэше и передаются xray-core без изменений.
Без `path` используется `/`, без `mode` — `auto`. TLS и REALITY настраиваются
обычными параметрами ссылки. В Clash YAML из `xhttp-opts` читаются `path`,
`host`, `mode` и `headers`.

Пример ссылки (UUID и адрес нужно заменить своими):

```text
vless://00000000-0000-0000-0000-000000000001@vpn.example.com:443?encryption=none&security=tls&sni=vpn.example.com&type=xhttp&path=%2Fvpn&mode=auto#XHTTP
```

После обновления клиента пересобери его и обнови подписку, чтобы новые поля
попали в кэш:

```sh
make install
xray-waybar-ctl update
xray-waybar-ctl reconnect
```

Установленный `xray-core` также должен поддерживать XHTTP:
[описание транспорта в Project X](https://xtls.github.io/en/config/transports/xhttp.html).

### Резервные каналы XHTTP

Если HTTPS-подписка Remnawave выдаёт дополнительный JSON для Happ, можно
включить `xhttp_failover: true` в `app.yaml` и выполнить
`xray-waybar-ctl update`. Установщик Ubuntu включает эту опцию для HTTPS
по умолчанию. При ручной установке она выключена.

Клиент запрашивает JSON с тем же HWID по адресу подписки, сверяет основной
VLESS/REALITY с исходной ссылкой и добавляет подходящие каналы `proxy-2`,
`proxy-3`, `proxy-4` и `a` с тем же UUID. Правила, DNS, порты и метки сокетов
задаёт локальный клиент. При сбое второго запроса он использует совпадающие
резервы из кэша. Если резервов нет, остаётся исходная ссылка.

Все каналы участвуют в параллельной [проверке Xray](https://xtls.github.io/en/config/observatory.html)
с интервалом 30 секунд. Для новых соединений [leastPing](https://xtls.github.io/en/config/routing.html)
выбирает доступный канал с наименьшей задержкой. Пока результатов нет,
используется TLS-резерв, если он задан. В режиме `direct` проверка отключена.
Число настроенных каналов видно в столбце `PATHS` команды `list` и в Waybar.
Для применения изменений выбери сервер ещё раз через `use` или перезапусти
`xray-autoconnect.service`.

## System-wide режим (весь трафик через VPN)

По умолчанию xray-waybar-ctl поднимает только локальный SOCKS5 на `127.0.0.1:1080`,
и приложения должны сами через него ходить. Чтобы весь трафик системы автоматически
шёл через VPN — включи system-wide режим через TUN.

### Установка

```sh
yay -S tun2socks            # gVisor-based, лежит в AUR
sudo make install-system    # systemd unit + polkit rule + pacman hook
```

`install-system` ставит:
- `xray-waybar-tun.service` (systemd unit для tun2socks)
- polkit-правило, разрешающее членам группы `wheel` поднимать/гасить именно этот unit без пароля
- pacman-хук, который реприменяет `cap_net_admin` на `/usr/bin/xray` после каждого `pacman -Syu`

Пользователь должен быть в группе `wheel` — иначе polkit откажет и `connect`
не сможет поднять TUN:

```sh
groups | grep -q wheel || sudo usermod -aG wheel "$USER"   # перелогиниться
```

В `~/.config/xray-waybar/app.yaml`:

```yaml
system_wide: true
```

После этого `xray-waybar-ctl connect` запускает xray и поднимает `xray-waybar-tun.service`
— весь IP-трафик уходит в `tun0`, кроме приватных подсетей:

- `10.0.0.0/8`
- `172.16.0.0/12`
- `192.168.0.0/16`

Они маршрутизируются мимо туннеля, как и был запрос. Список захардкожен в
`configs/systemd/xray-waybar-tun.service` — если нужны ещё bypass-CIDR, добавляй
`ExecStartPost`/`ExecStopPost` строки там и `sudo systemctl daemon-reload`.

`disconnect` останавливает unit перед тем как глушить xray (иначе пакеты ушли бы
в мёртвый SOCKS5). Если хочешь убрать system-wide вообще — `sudo make uninstall-system`.

Проверка:
```sh
ip route                                # должен быть `default dev tun0 metric 1`
curl https://ifconfig.me                # IP сервера, не твой
curl http://10.0.0.1                    # идёт напрямую (если этот хост у тебя есть)
```

## Мониторинг и автореконнект

```sh
make install-monitor
```

Ставит и включает три user-юнита:

- `xray-waybar-ping.timer` — раз в 30s гоняет ping-батч, чтобы тултип и
  меню walker показывали актуальные латентности.
- `xray-waybar-watchdog.service` — long-lived демон с внутренним 10s
  loop. Ловит две вещи: (1) xray умер за tun2socks → автореконнект,
  (2) система проснулась после suspend → tear down + reconnect через
  D-Bus signal `PrepareForSleep` от logind.
- `xray-waybar-geo.timer` — раз в сутки обновляет `geoip.dat` /
  `geosite.dat` из `roscomvpn-geo*` GitHub Releases.

`test` проверяет HTTP-запрос через прокси, а фоновый `ping` — только
доступность TCP-порта. Успешный TCP-пинг не отменяет ошибку последнего
URL-теста: сервер с открытым портом может не пропускать трафик через
TLS/REALITY/XHTTP. Результаты сохраняются отдельно в `url_test` и `tcp_ping`
в `state.json`; поля `alive`, `latency_ns` и `error` отражают итоговый статус
для панели. До первого URL-теста отображается TCP-результат. В старом
`state.json` источник проверки неизвестен — запусти `xray-waybar-ctl test`
после обновления, чтобы получить полноценные результаты.

Снять: `make uninstall-monitor`.

Логи watchdog'а:

```sh
systemctl --user status xray-waybar-watchdog.service
journalctl --user -u xray-waybar-watchdog.service -f
```

## Меню переключения

Команда `xray-waybar-ctl menu` поднимает `walker --dmenu` со списком
серверов; первой строкой — текущий профиль. Выбор сервера → `use`,
выбор `Profile: …` → второй walker с вариантами `routing_profile`
(proxy-all / direct / smart / whitelist / custom URL). Запись идёт в
`state.json` и перебивает значение из `app.yaml` до
`xray-waybar-ctl profile reset`.

Биндить на хоткей оконного менеджера или на `on-click` модуля Waybar.
`walker` должен быть в `$PATH` — иначе `menu` вернёт ошибку, остальной
CLI работает.

## Waybar

`~/.config/waybar/config.jsonc`:

```jsonc
"custom/vpn": {
    "exec": "xray-waybar-ctl status",
    "interval": 5,
    "return-type": "json",
    "on-click":        "xray-waybar-ctl toggle",
    "on-click-right":  "xray-waybar-ctl reconnect",
    "on-scroll-up":    "xray-waybar-ctl use-next",
    "on-scroll-down": "xray-waybar-ctl use-prev"
}
```

`~/.config/waybar/style.css`:

```css
#custom-vpn               { color: @disabled-color; padding: 0 8px; }
#custom-vpn.connected     { color: @green; }
#custom-vpn.loading       { color: @yellow; }
#custom-vpn.error         { color: @red; }
#custom-vpn.degraded      { color: @orange; }  /* system_wide=true но TUN не активен */
```

После правок: `pkill -SIGUSR2 waybar`.

## Разработка

```sh
make test       # юнит-тесты
make vet
make build      # выдаёт ./xray-waybar-ctl
```

Проверка реального HTTP-запроса через локальные XHTTP и XHTTP+REALITY
туннели (нужен `xray` в `$PATH`, внешняя сеть не используется):

```sh
XRAY_INTEGRATION=1 go test ./internal/tester -run TestXHTTPTunnel -v
```

## Лицензия

MIT.
