---
name: Routing rules web UI
overview: Два одинаковых control-plane приложения (Ingress/Egress) с web UI правил, весь трафик — SOCKS5 по ssh -L, на каждой ноде mihomo решает по домену или CIDR; AI-домены уходят в IPRoyal по HTTP CONNECT с именем хоста.
todos:
  - id: phase0-rulesd
    content: "Каркас rulesd: YAML rules + web UI + systemd, bind 127.0.0.1"
    status: in_progress
  - id: phase1-egress
    content: "Egress: mihomo socks-port, AI → IPRoyal HTTP; ingress → egress через ssh -L до mihomo"
    status: pending
  - id: phase2-ingress
    content: "Ingress: mihomo socks-port, ru → direct, остальное → egress; Mac через ssh -L"
    status: pending
  - id: phase3-cleanup
    content: "Импорт socks-cidrs в ip_cidr-правила, снос TUN/tun2socks, health в UI"
    status: pending
isProject: false
---

# План: Ingress/Egress с web UI правил

```mermaid
flowchart LR
  Surge[Surge на Mac] -->|SOCKS5 + домен| L1["Mac 127.0.0.1:1080 (ssh -L)"]
  Browser[Браузер] -->|SOCKS5 + домен| L1
  L1 -->|SSH| IM["ingress: mihomo socks 127.0.0.1:1080"]
  IM -->|"ru → DIRECT"| Inet1[Internet]
  IM -->|"остальное → egress"| L2["ingress 127.0.0.1:16154 (ssh -L)"]
  L2 -->|SSH| EM["egress: mihomo socks 127.0.0.1:1080"]
  EM -->|"AI → iproyal, HTTP CONNECT по имени"| IPRoyal
  EM -->|"остальное → DIRECT"| Inet2[Internet]
```

Сейчас: relay гонит почти всё на egress через TUN; split на egress — **ipset + tun2socks по IP** ([`roles/egress/socks-cidrs.list`](roles/egress/socks-cidrs.list), [`tun2socks`](roles/egress/bin/selfvpn-tun2socks)). Это не умеет `CONNECT chatgpt.com` — только `CONNECT <ip>`, из-за чего IPRoyal режет ChatGPT.

## Решение (зафиксировано)

- **Никакого TUN.** Весь клиентский трафик — SOCKS5: Surge на Mac (и/или браузер) → `ssh -L` → mihomo на ingress → `ssh -L` → mihomo на egress. Прозрачного перехвата (iptables REDIRECT/TPROXY, ipset) нет и не нужно.
- **Имя хоста доходит само.** Surge и браузер с удалённым резолвом передают в SOCKS5 домен (`ATYP=DOMAINNAME`), а не IP. Поэтому правила по домену работают как есть, и `CONNECT chatgpt.com:443` в IPRoyal получается естественно.
- **Один бинарь / один стек**, роль задаётся конфигом: `ingress` | `egress`. Обе роли рендерят одинаковый вход — `socks-port` на `127.0.0.1`.
- **Data plane:** [mihomo](https://github.com/MetaCubeX/mihomo). Outbound в IPRoyal — `http://` (CONNECT с hostname). Sniffer с `override-destination` оставлен страховкой: если клиент всё-таки пришлёт голый IP, mihomo подставит домен из SNI.
- **Control plane:** `rulesd` на Go, UI на HTMX, правила в `/etc/selfvpn/rules.yaml`. UI только редактирует правила и делает apply (рендер → `mihomo -t` → замена → reload с откатом).
- **UI bind:** только `127.0.0.1`, доступ с Mac через `ssh -L 8080:127.0.0.1:8080`. Сделано: проверка `Host` (DNS rebinding) и `Sec-Fetch-Site`/`Origin` (CSRF). Токен — позже.

## Модель правил

Типы совпадения:

| match | пример | рендер mihomo | когда срабатывает |
|---|---|---|---|
| `domain_suffix` | `chatgpt.com`, `ru` (`.ru`/`*.ru` нормализуются) | `DOMAIN-SUFFIX,chatgpt.com,…` | домен и все поддомены |
| `domain` | `api.openai.com` | `DOMAIN,api.openai.com,…` | ровно этот домен |
| `ip_cidr` | `91.108.4.0/22`, `2001:67c:4e8::/48`, `1.2.3.4` | `IP-CIDR[6],91.108.4.0/22,…,no-resolve` | соединение пришло **с IP** в этой сети |

- Правила проверяются сверху вниз, первое совпадение побеждает; в конце `MATCH,<default>`.
- `ip_cidr` рендерится с `no-resolve`: срабатывает на соединения, которые пришли с IP (Telegram, приложения с зашитыми адресами), и **не** резолвит домены ради проверки. Иначе каждое соединение по домену, дошедшее до CIDR-правила, вызывало бы DNS-запрос. Следствие: CIDR-правилом нельзя поймать сайт, который клиент открывает по имени, — для этого есть `domain`/`domain_suffix`.
- `ip_cidr → iproyal` отправит в IPRoyal `CONNECT <ip>:443` — ровно то, что IPRoyal режет для части адресов Cloudflare. Для AI-сервисов используйте доменные правила.
- CIDR приводится к виду сети (`10.1.2.3/8` → `10.0.0.0/8`), голый IP — к `/32` или `/128`; дубликаты ловятся после нормализации.

**Ingress:** `domain_suffix ru → direct`, default `egress`.
**Egress:** `domain_suffix chatgpt.com, openai.com, oaistatic.com, claude.ai, anthropic.com, claudeusercontent.com → iproyal`, default `direct`.

IPRoyal credentials — из существующего [`/etc/selfvpn/env`](roles/egress/egress.conf.example) (`SOCKS5_URL` → тот же user/pass/host, схема `http://`).

## Туннели: `ssh -L` до mihomo, не `ssh -D`

`ssh -D` поднимает SOCKS **внутри sshd**: соединения в интернет открывает сам sshd, и mihomo с правилами вообще не участвует. На обоих плечах нужен проброс порта до SOCKS-входа mihomo:

```bash
# Mac → ingress (Surge и браузер смотрят в 127.0.0.1:1080 на Mac; 8080 — UI)
ssh -N -L 1080:127.0.0.1:1080 -L 8080:127.0.0.1:8080 ingress

# ingress → egress (rulesd -egress-socks 127.0.0.1:16154)
ssh -N -L 16154:127.0.0.1:1080 egress
```

Для долгой жизни: systemd-юнит (или `autossh`) с `Restart=always`, в ssh — `ServerAliveInterval 15`, `ServerAliveCountMax 3`, `ExitOnForwardFailure yes`. На ingress это `selfvpn-link-egress.service`; на Mac — LaunchAgent или Surge-независимый `autossh`.

## Настройки Surge

1. **Петля.** Surge перехватывает весь трафик, включая сам `ssh` до ingress. Первым правилом: `IP-CIDR,<IP ingress>/32,DIRECT,no-resolve` (или `PROCESS-NAME,ssh,DIRECT`), иначе туннель не поднимется.
2. **Домен, а не IP.** Политика с SOCKS должна получать имя хоста. В enhanced mode Surge использует fake-IP и отдаёт прокси домен. Проверка: в логе mihomo на ingress — `chatgpt.com:443`, а не `104.18.x.x:443`.
3. **UDP.** SOCKS через `ssh -L` несёт только TCP. QUIC/HTTP3 не пройдёт — браузеры откатятся на TCP (это нормально). Звонки/игры/WebRTC по UDP через туннель не пойдут: в Surge явно выбрать поведение для UDP этой политики (`udp-policy-not-supported-behaviour`): `DIRECT` (UDP мимо туннеля, с IP Mac) или `REJECT` (не работает, но не утекает).
4. **DNS.** С fake-IP и доменом в SOCKS резолв делают серверы: `ru` — ingress, остальное — egress.
5. **Браузер напрямую в SOCKS:** Firefox — «Proxy DNS when using SOCKS v5»; Chromium с `--proxy-server=socks5://127.0.0.1:1080` резолвит удалённо сам.

## Фазы

### Фаза 0 — каркас (сделано, кроме systemd)
- `rulesd`: правила (domain/domain_suffix/ip_cidr), валидация по роли, рендер mihomo, Apply с `mihomo -t` и откатом, дашборд health.
- Осталось: `deploy/selfvpn-rulesd.service` для обеих ролей.

### Фаза 1 — Egress: ChatGPT/Claude через IPRoyal по имени
1. На egress: mihomo + `deploy/selfvpn-mihomo.service` (`mihomo -d /etc/selfvpn -f /etc/selfvpn/mihomo.yaml`, `Restart=on-failure`). `rulesd -role egress -core /usr/local/bin/mihomo -reload 'systemctl restart selfvpn-mihomo'`.
2. На ingress: `ssh -L 16154:127.0.0.1:1080 egress` **вместо** нынешнего способа (если сейчас там `ssh -D` — заменить).
3. Временно, до фазы 2: Mac → `ssh -L 1080:127.0.0.1:16154 ingress` — прямо в egress mihomo. Surge → SOCKS `127.0.0.1:1080`.
4. Проверка:
   - `curl -x socks5h://127.0.0.1:1080 -sv https://chatgpt.com` с Mac — не `PR_END_OF_FILE`, ответ от Cloudflare;
   - лог mihomo на egress: `chatgpt.com:443 match DomainSuffix(chatgpt.com) using iproyal`;
   - `curl -x socks5h://127.0.0.1:1080 https://ifconfig.me` — IP egress (default `direct`);
   - Claude/Cursor/Office не регрессируют.
5. Rollback: на Mac вернуть прежний SOCKS-туннель; на ingress — прежний линк на egress.

### Фаза 2 — Ingress: `ru → direct`
1. На ingress: mihomo + rulesd `-role ingress -egress-socks 127.0.0.1:16154`.
2. Mac → `ssh -L 1080:127.0.0.1:1080 ingress` (теперь в ingress mihomo).
3. Проверка: `curl -x socks5h://127.0.0.1:1080 https://ifconfig.me` — IP egress; любой `.ru`-сервис, показывающий IP, — IP ingress; ChatGPT по-прежнему через IPRoyal.

### Фаза 3 — уборка
- Импорт `socks-cidrs.list` в `ip_cidr`-правила (кнопка/команда `rulesd import`), чтобы ничего не потерять при сносе tun2socks.
- Снести TUN-линк и tun2socks, когда весь трафик идёт через SOCKS и проверен.
- Health в UI: SOCKS-вход mihomo слушает, линк ingress → egress жив (TCP-коннект к `egress-socks`), IPRoyal отвечает (HTTP-проба), последний apply и ошибки mihomo. Через `external-controller: 127.0.0.1:9090` (с `secret`) — живые соединения: домен → правило → outbound.

## Открытые вопросы
- Sniffer с `override-destination` для соединений, пришедших с IP: после подмены на домен из SNI проверить на реальном mihomo, что `ip_cidr`-правила для такого соединения всё ещё срабатывают (а не только доменные). Если нет — выключать подмену для CIDR-сценариев через `sniffer.skip-domain` или отказаться от `parse-pure-ip`.
- telemt: остаётся ли он и как ходит — если через тот же SOCKS, отдельной работы нет.

## Что сознательно не делаем
- Прозрачный перехват (TUN, iptables REDIRECT/TPROXY, ipset).
- Публичный UI на 0.0.0.0 без auth.
- Разные приложения на ingress и egress — один код, разные роли.

## Критерий успеха
С Mac через Surge открывается `chatgpt.com` (не `PR_END_OF_FILE`), в UI на egress видно правило `chatgpt.com → iproyal`, правила меняются и применяются из UI без ручного SSH-редактирования; TUN/tun2socks больше не нужны.
