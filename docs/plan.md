---
name: Routing rules web UI
overview: Два одинаковых control-plane приложения (Ingress/Egress) с web UI для правил по схеме с рисунка, плюс domain-aware выход в IPRoyal по HTTP CONNECT с именем хоста — иначе ChatGPT снова упрётся в запрет CONNECT по IP.
todos:
  - id: phase0-rulesd
    content: "Каркас rulesd: YAML rules + API + web UI + systemd, bind 127.0.0.1"
    status: pending
  - id: phase1-mihomo-http
    content: "Egress: mihomo domain→IPRoyal HTTP; вынести ChatGPT/Claude из socks-cidrs; rollback-скрипт"
    status: pending
  - id: phase2-ingress-ru
    content: "Ingress: правила *.ru→direct, default→egress; тот же UI"
    status: pending
  - id: phase3-docs-health
    content: Импорт socks-cidrs, health в UI, README по ssh -L
    status: pending
isProject: false
---

# План: Ingress/Egress с web UI правил

Схема с рисунка (целевая):

```mermaid
flowchart LR
  Mac["Mac (Surge / браузер)"] -->|"SOCKS5 по ssh -L"| Ingress
  Ingress -->|"*.ru"| Inet1[Internet]
  Ingress -->|"SOCKS5 по ssh -L"| Egress
  Egress -->|chatgpt claude etc HTTP by domain| IPRoyal
  Egress -->|other| Inet2[Internet]
```

Сейчас: relay гонит почти всё на egress; split на egress — **ipset + tun2socks по IP** ([`roles/egress/socks-cidrs.list`](roles/egress/socks-cidrs.list), [`tun2socks`](roles/egress/bin/selfvpn-tun2socks)). Это не умеет `CONNECT chatgpt.com` — только `CONNECT <ip>`, из‑за чего IPRoyal режет ChatGPT.

## Решение (зафиксировано)

- **Один бинарь / один стек**, роль задаётся конфигом: `ingress` | `egress`.
- **Data plane:** [mihomo](https://github.com/MetaCubeX/mihomo) с правилами **по домену** и `sniffer.override-destination`; outbound в IPRoyal — **`http://`** (CONNECT с hostname). Остальной трафик — `direct`. (sing-box отвергнут: в 1.13+ нет подмены destination на sniffed-домен, CONNECT уходит по IP.)
- **Control plane:** лёгкий web UI + API на каждой ноде (Go или Python FastAPI — дефолт **Go**, один static UI).
- **Правила** в YAML на диске (`/etc/selfvpn/rules.yaml`), UI только редактирует и делает `apply` (reload mihomo / regenerate config). Без «магии» в iptables руками из браузера.
- **UI bind:** только `127.0.0.1` + доступ с Mac через `ssh -L` (токен в заголовке — позже). Не светить в интернет. Уже сделано: проверка `Host` (DNS rebinding) и `Sec-Fetch-Site`/`Origin` (CSRF) — без этого loopback не защищает от сайтов, открытых в браузере на Mac.
- Ingress в вашей терминологии = текущий **relay**; Egress = текущий **egress**. Существующие TUN/SSH-линки и telemt **не ломаем** в первой итерации — UI и domain-split сажаем рядом, затем постепенно переводим AI-список с tun2socks.

## Модель правил

**Ingress (`role: ingress`):**
- `match: domain_suffix .ru` → `outbound: direct`
- `match: default` → `outbound: egress` (как сейчас — в туннель на egress)

**Egress (`role: egress`):**
- `match: domain_suffix` / `domain` для `chatgpt.com`, `openai.com`, `claude.ai`, … → `outbound: iproyal-http`
- `match: default` → `outbound: direct`

IPRoyal credentials брать из существующего [`/etc/selfvpn/env`](roles/egress/egress.conf.example) (`SOCKS5_URL` → тот же user/pass/host, схема `http://`).

## Фазы

### Фаза 0 — каркас (без смены datapath)
- Репозиторий: `apps/rulesd/` — API (`GET/PUT /api/rules`, `POST /api/apply`, `GET /api/status`) + минимальный web UI (списки правил, сохранить, применить).
- Systemd unit `selfvpn-rulesd.service` для обеих ролей.
- Apply пока только пишет YAML и умеет **validate**; datapath ещё старый.

### Фаза 1 — Egress: ChatGPT/Claude через domain HTTP
- **Сначала SOCKS-цепочка** (см. «Клиентский путь»): egress mihomo `socks-port`, ingress → egress через `ssh -L` до mihomo. Без iptables.
- Для tun-пути, если он остаётся: поднять mihomo на egress и завести в него трафик из туннеля через **TPROXY** (не REDIRECT, см. «Фаза 1 детально → A»).
- Перехватывать **весь TCP 80/443** из туннеля, решение «iproyal или direct» принимает mihomo по SNI (см. «Фаза 1 детально → B»). Правила в UI — единственный источник правды; ipset с адресами AI больше не нужен.
- Вынести OpenAI/Claude из [`socks-cidrs.list`](roles/egress/socks-cidrs.list) в rules → `iproyal`.
- Проверка: `chatgpt.com` даёт 200 через cascade; Claude/Cursor/Office не регрессируют.
- Rollback: `systemctl stop selfvpn-mihomo` (снимает перехват, см. B.3) + вернуть хосты в socks-cidrs + restart tun2socks.

## Клиентский путь: Surge и браузер через SOCKS

На Mac стоит Surge: он забирает весь трафик и отдаёт его в локальный SOCKS, который через SSH ведёт на ingress. Браузер на том же Mac может ходить в тот же SOCKS на `localhost` напрямую. Отсюда главное следствие: **имя хоста доходит до серверов само**. Surge, как и браузер с удалённым резолвом, передаёт в SOCKS5 домен (`ATYP=DOMAINNAME`), а не IP. Значит, по этому пути **не нужны ни sniffing, ни TPROXY, ни ipset**: правила по домену работают как есть, и `CONNECT chatgpt.com:443` в IPRoyal получается естественно.

```mermaid
flowchart LR
  Surge[Surge на Mac] -->|SOCKS5 + домен| L1["127.0.0.1:1080 (ssh -L)"]
  Browser[Браузер] -->|SOCKS5 + домен| L1
  L1 -->|SSH| IM["ingress: mihomo socks 127.0.0.1:1080"]
  IM -->|"ru → DIRECT"| Inet1[Internet]
  IM -->|"остальное → egress"| L2["ingress 127.0.0.1:16154 (ssh -L)"]
  L2 -->|SSH| EM["egress: mihomo socks 127.0.0.1:1080"]
  EM -->|"AI → iproyal, HTTP CONNECT по имени"| IPRoyal
  EM -->|"остальное → DIRECT"| Inet2[Internet]
```

### Главное условие: `ssh -L` до mihomo, а не `ssh -D`

`ssh -D` поднимает SOCKS **внутри sshd**: соединения в интернет открывает сам sshd, и mihomo с его правилами вообще не участвует. Поэтому на обоих плечах нужен проброс порта до SOCKS-входа mihomo:

```bash
# Mac → ingress (Surge и браузер смотрят в 127.0.0.1:1080 на Mac)
ssh -N -L 1080:127.0.0.1:1080 -L 8080:127.0.0.1:8080 ingress

# ingress → egress (то, что рендер называет egress-socks = 127.0.0.1:16154)
ssh -N -L 16154:127.0.0.1:1080 egress
```

Если сейчас `127.0.0.1:16154` на ingress — это `ssh -D` до egress, то правила egress (и IPRoyal) по этому пути **не применяются**. Это надо поменять в первую очередь.

Для долгой жизни туннелей: `autossh` или systemd-юнит с `Restart=always`, плюс `ServerAliveInterval 15`, `ServerAliveCountMax 3`, `ExitOnForwardFailure yes`.

### Что меняется в рендере

- **egress получает SOCKS-вход** `socks-port: 1080` на `127.0.0.1`, в дополнение к tproxy (A), если tun-путь ещё нужен. Сейчас у egress рендерится только `redir-port`, и прийти через SOCKS ему некуда.
- sniffer оставляем: он нужен для клиентов, которые всё-таки шлют IP, и для tun-пути. Для SOCKS-соединений с доменом он ничего не ломает.
- Тест: egress рендерит `socks-port` на loopback, ingress шлёт `egress` в `socks5` на `egress-socks`.

### Настройки Surge, без которых будет плохо

1. **Петля.** Surge перехватывает весь трафик, включая сам `ssh` до ingress. Если его соединение уйдёт в SOCKS, который и есть этот `ssh`, туннель не поднимется. Нужно правило в самом начале: `IP-CIDR,<IP ingress>/32,DIRECT,no-resolve` (или `PROCESS-NAME,ssh,DIRECT`).
2. **Домен, а не IP.** Политика с SOCKS должна получать имя хоста. В enhanced mode Surge использует fake-IP и отдаёт прокси домен. Проверить в логе mihomo на ingress: в строках должно быть `chatgpt.com:443`, а не `104.18.x.x:443`.
3. **UDP.** SOCKS через `ssh -L` несёт только TCP: SSH не пробрасывает UDP. Значит:
   - QUIC и HTTP/3 по этому пути не пройдут, и браузеры откатятся на TCP. Это даже хорошо: проблема QUIC из блока A здесь снимается сама;
   - звонки, игры и WebRTC по UDP через туннель работать не будут. В Surge нужно явно решить, что делать с UDP для этой политики (`udp-policy-not-supported-behaviour`): `DIRECT` (UDP идёт мимо туннеля, с IP Mac) или `REJECT` (не работает, зато ничего не утекает). Выбор за вами.
4. **DNS.** С fake-IP и доменом в SOCKS резолв происходит на сервере: `.ru` резолвит ingress, остальное резолвит egress. Локальный DNS Mac наружу видит только Surge.
5. **Браузер напрямую в SOCKS:** Firefox — включить «Proxy DNS when using SOCKS v5». Chromium с `--proxy-server=socks5://127.0.0.1:1080` сам резолвит удалённо.

### Как это меняет фазы

- **Фаза 1 начинается с SOCKS-цепочки**, без iptables:
  1. На egress: mihomo с `socks-port`, правила AI → `iproyal`.
  2. На ingress: `ssh -L 16154:127.0.0.1:1080 egress` вместо `-D`.
  3. Временно `ingress default = egress` без mihomo на ingress: Mac → `ssh -L 1080:127.0.0.1:16154 ingress`, то есть прямо в egress mihomo. Уже на этом шаге ChatGPT заработает.
- **Фаза 2** (ingress mihomo, `ru → DIRECT`) встаёт между ними: Mac → `ssh -L 1080:127.0.0.1:1080 ingress`.
- **Блоки A и B ниже (TPROXY, перехват 80/443)** нужны **только для трафика, который приходит на egress через tun**, а не через SOCKS: старый tun-путь, telemt, другие устройства. Если весь клиентский трафик идёт через Surge и SOCKS, A и B можно отложить или не делать вовсе.

## Фаза 1 детально

### A. Как трафик попадает в mihomo (TPROXY вместо REDIRECT)

**Проблема.** Исходный план — `iptables -t nat -j REDIRECT --to-ports 7892` в PREROUTING. REDIRECT в PREROUTING переписывает адрес назначения на **основной адрес входящего интерфейса** (адрес tun), а не на 127.0.0.1. Рендер же даёт `allow-lan: false`, `bind-address: 127.0.0.1` — mihomo слушает только loopback, и перенаправленные пакеты в него не попадут: соединения из туннеля просто повиснут/получат RST.

**Решение — TPROXY** (mangle, до маршрутизации; адрес назначения не переписывается, mihomo берёт его из сокета):

```bash
TUN=<интерфейс туннеля от ingress>   # тот же, что использует selfvpn-tun2socks
MARK=0x1                             # метка «доставить локально»
MIHOMO_MARK=0x55                     # routing-mark исходящих сокетов mihomo (render.DefaultRoutingMark)
TPROXY_PORT=7893

# 1. policy routing: всё с меткой 0x1 — в локальную доставку
ip rule add fwmark $MARK lookup 100 priority 100
ip route add local 0.0.0.0/0 dev lo table 100

# 2. своя цепочка в mangle
iptables -t mangle -N SELFVPN_MIHOMO
iptables -t mangle -A SELFVPN_MIHOMO -m mark --mark $MIHOMO_MARK -j RETURN          # петля (на будущее, если ловим OUTPUT)
iptables -t mangle -A SELFVPN_MIHOMO -d 0.0.0.0/8,10.0.0.0/8,127.0.0.0/8,169.254.0.0/16,172.16.0.0/12,192.168.0.0/16,224.0.0.0/4,240.0.0.0/4 -j RETURN
iptables -t mangle -A SELFVPN_MIHOMO -m set --match-set socks-cidrs dst -j RETURN  # переходный период: пусть старый tun2socks-список живёт (B.4)
iptables -t mangle -A SELFVPN_MIHOMO -p tcp -m multiport --dports 80,443 \
  -j TPROXY --on-ip 127.0.0.1 --on-port $TPROXY_PORT --tproxy-mark $MARK
iptables -t mangle -I PREROUTING 1 -i $TUN -j SELFVPN_MIHOMO
```

- Ловим **только PREROUTING с `$TUN`**: это и есть трафик с Mac через ingress. Локальные процессы egress (apt, сам ssh) не трогаем — тогда петля невозможна в принципе: исходящие сокеты mihomo идут через OUTPUT, а не через PREROUTING. `routing-mark` всё равно оставляем — пригодится, если позже захотим ловить OUTPUT (там TPROXY не работает, нужен mark + reroute).
- Правило вставляется **первым** в PREROUTING (`-I ... 1`), чтобы сработать раньше маркировки tun2socks.
- `--on-ip 127.0.0.1` позволяет mihomo остаться на loopback (`allow-lan: false`) — наружу он не слушает.

**Изменения в коде (`internal/render`):**
- `Options.InboundMode`: `tproxy` (по умолчанию для egress) | `redir` (оставить для отладки).
- Для `tproxy`: `tproxy-port: 7893` вместо `redir-port`; `DefaultTProxyPort = 7893`.
- Тест: egress рендерит `tproxy-port`, не рендерит `redir-port`; `bind-address` по-прежнему `127.0.0.1`.

**Запасной вариант**, если TPROXY по какой-то причине недоступен (ядро без `xt_TPROXY`): `-t nat -j DNAT --to-destination 127.0.0.1:7892` + `sysctl -w net.ipv4.conf.$TUN.route_localnet=1` и `redir-port`. Только TCP, и `route_localnet` ослабляет защиту loopback на этом интерфейсе — поэтому не по умолчанию.

**QUIC (UDP/443).** ChatGPT и Cloudflare охотно идут по HTTP/3; TCP-перехват его не видит, и часть запросов уйдёт мимо mihomo по IP. На первом этапе — запретить, чтобы клиенты откатились на TCP:

```bash
iptables -I FORWARD 1 -i $TUN -p udp --dport 443 -j REJECT --reject-with icmp-port-unreachable
```

(Позже можно ловить UDP тем же TPROXY — mihomo умеет sniff QUIC, — но это отдельный шаг с отдельной проверкой.)

**IPv6.** Если по туннелю ходит IPv6 — повторить всё в `ip6tables` / `ip -6 rule` либо резать v6 на `$TUN`, иначе v6-трафик обойдёт перехват.

**Проверка A:**
1. `mihomo -t` на отрендеренном конфиге проходит, `ss -ltnp | grep 7893` — слушает `127.0.0.1:7893`.
2. С Mac: `curl -sv https://example.org` — 200; в логе mihomo строка `example.org:443 match Match using DIRECT`.
3. `curl -sv https://chatgpt.com` — не `PR_END_OF_FILE`; в логе mihomo `chatgpt.com ... using iproyal`; на логирующем прокси (как в локальном тесте) — `CONNECT chatgpt.com:443`, а не по IP.
4. `curl --http3-only https://cloudflare-quic.com` с Mac падает (QUIC закрыт), обычный `curl` проходит.

### B. Правила в UI — единственный источник правды

**Проблема.** UI редактирует **домены**, а перехват по исходному плану шёл по **ipset с IP-адресами AI**. Добавленное в UI правило ничего не делает, если IP этого домена нет в ipset; а у Cloudflare IP общие и меняются — ipset будет вечно отставать.

**Решение.** Перехватывать в mihomo **весь** TCP 80/443 из туннеля (A), а выбор делать правилами mihomo: совпало по домену → `iproyal`, иначе `MATCH,DIRECT`. Тогда:
- новый домен в UI начинает работать сразу после «Применить», без правки ipset/iptables;
- лишний перехват безвреден: не совпавшее с правилами уходит `DIRECT` (тот же выход, что и раньше).

Почему не «наполнять ipset по DNS» (dnsmasq `nftset=`/`ipset=`): egress **не видит DNS-запросов** клиентов — Mac резолвит у себя или через ingress. Пришлось бы тащить DNS через egress, это отдельная большая задача и всё равно гонка «IP появился в ipset позже первого SYN».

**B.1. Что меняется в рендере**
- `sniffer`: явно `force-dns-mapping: true` (поле уже есть, не выставлено), `parse-pure-ip: true` (есть). Порты sniff: TLS `443`, HTTP `80` — как сейчас.
- `sniffer.skip-domain`: пусто по умолчанию; поле в модели, чтобы при проблемах с конкретным сервисом можно было исключить его из подмены.
- Пустой `rules` в UI = чистый `MATCH,DIRECT` — это корректный «прозрачный» режим, тест на это.

**B.2. Цена и как её держать**
- Весь веб из туннеля идёт через userspace-прокси. Для личного VPN на VPS это единицы–десятки Мбит/с — mihomo справляется; замерить `iperf`/скачиванием до и после.
- Проблема ECH: браузер с secure DNS (DoH) к сайтам на Cloudflare может слать **ECH**, тогда видимый SNI = `cloudflare-ech.com`, а не `chatgpt.com`, и правило не сработает. Проверка: `chrome://net-internals` / лог mihomo — если видим `cloudflare-ech.com`, то либо выключить secure DNS в браузере на Mac, либо резать HTTPS-записи (тип 65) на резолвере, которым пользуется Mac. Отдельно проверить, пропускает ли IPRoyal `CONNECT cloudflare-ech.com:443` — если да, правило `domain cloudflare-ech.com → iproyal` закрывает вопрос, но отправит в IPRoyal **все** ECH-сайты Cloudflare; решать осознанно.

**B.3. Fail-open: mihomo упал — интернет не пропал**

Раз через mihomo идёт весь веб, его падение не должно класть туннель. Правила iptables/ip rule вешаются на жизненный цикл юнита, а не ставятся навсегда:

```ini
# /etc/systemd/system/selfvpn-mihomo.service
[Service]
ExecStart=/usr/local/bin/mihomo -d /etc/selfvpn -f /etc/selfvpn/mihomo.yaml
ExecStartPost=/usr/local/sbin/selfvpn-mihomo-intercept up
ExecStopPost=/usr/local/sbin/selfvpn-mihomo-intercept down
Restart=on-failure
RestartSec=2
```

- `selfvpn-mihomo-intercept up|down` — идемпотентный скрипт из блока A (`-C` перед `-A`, `down` удаляет цепочку, `ip rule`, `ip route` и REJECT для QUIC). `ExecStopPost` выполняется и при падении процесса.
- `up` ждёт, пока `127.0.0.1:7893` начнёт слушать (до ~5 с), иначе не включает перехват и выходит с ошибкой.
- `RULESD_RELOAD_CMD=systemctl restart selfvpn-mihomo` — откат в rulesd (уже есть) вернёт прежний конфиг и перезапустит юнит.

**B.4. Переход с socks-cidrs без «большого взрыва»**
1. Включить A+B с `RETURN` для `socks-cidrs` (как в цепочке выше) — старый tun2socks-список работает как раньше, всё остальное 80/443 идёт через mihomo `DIRECT`. Риск минимальный: поведение для пользователя не меняется.
2. Убрать из `socks-cidrs.list` диапазоны OpenAI/Anthropic; домены уже есть в seed правил → они идут в mihomo → `iproyal` по имени. Проверить ChatGPT/Claude.
3. Остальные записи socks-cidrs (Azure tags и т.п.) переносить по одной: либо доменом в UI, либо (если нужен именно IP) — добавить в модель `match: ip_cidr` → `IP-CIDR,<cidr>,iproyal,no-resolve`. Когда список пуст — убрать `RETURN` и tun2socks.

**B.5. Что показать в UI (фаза 3, но закладываем сейчас)**
- Health «Перехват»: `iptables -t mangle -C PREROUTING -i $TUN -j SELFVPN_MIHOMO` → ok/err; `ip rule` с fwmark 0x1 есть.
- Включить `external-controller: 127.0.0.1:9090` с `secret` и через него показывать живые соединения: домен → правило → outbound. Это главный инструмент отладки «почему chatgpt пошёл не туда».

**Порядок работ фазы 1**

| # | Шаг | Где | Готово, когда |
|---|-----|-----|---------------|
| 1 | `InboundMode=tproxy`, `tproxy-port`, `force-dns-mapping`, `skip-domain` в рендере + тесты | `internal/render` | `go test` зелёный, `mihomo -t` проходит |
| 2 | `selfvpn-mihomo-intercept up/down` (идемпотентный, IPv4 + решение по v6, REJECT UDP/443) | `deploy/` (новый) | `up; up; down; down` без ошибок, после `down` правил нет |
| 3 | `selfvpn-mihomo.service` с ExecStartPost/ExecStopPost, `selfvpn-rulesd.service` | `deploy/` | `kill -9` mihomo → перехват снят, туннель жив, юнит поднялся сам |
| 4 | Включить на egress с `RETURN socks-cidrs` (B.4.1) | сервер | Проверки A.1–A.4; замер скорости до/после |
| 5 | Убрать OpenAI/Anthropic из socks-cidrs (B.4.2) | сервер | ChatGPT 200, Claude/Cursor/Office без регрессий |
| 6 | Проверить ECH (B.2) | Mac | В логе mihomo `chatgpt.com`, а не `cloudflare-ech.com` |

### Фаза 2 — Ingress: правила `*.ru` → direct
- На relay/ingress: правила «суффикс `.ru` → direct», остальное → egress tunnel.
- UI те же экраны, другой набор outbound’ов.
- Осторожно с DNS: резолв должен быть согласован с match (иначе «мимо» по IP).

### Фаза 3 — полировка
- Импорт текущего `socks-cidrs.list` в YAML.
- Health в UI (IPRoyal HTTP probe, last apply, ошибки mihomo).
- Документация в README + как открыть UI с Mac (`ssh -L 8080:127.0.0.1:8080`).

## Что сознательно не делаем в первой поставке
- Публичный UI на 0.0.0.0 без auth.
- Полная замена всего tun2socks/Azure tags одним махом.
- Отдельные разные приложения на ingress и egress — один код, разные roles.

## Критерий успеха
С Mac через текущий cascade открывается `chatgpt.com` (не `PR_END_OF_FILE`), при этом в UI на egress видно правило `chatgpt → iproyal-http`, apply без SSH-ручного редактирования списков; SOCKS/tun2socks для остального списка жив или явно переведён.
