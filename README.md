# route_to_hell

Приложение с web UI для правил маршрутизации на ingress и egress. Один код, роль задаётся конфигом (`role: ingress` или `role: egress`).

![scheme](docs/scheme.png)

```mermaid
flowchart LR
  Mac["Mac (Surge / браузер)"] -->|"SOCKS5 по ssh -L"| Ingress
  Ingress -->|"*.ru"| Inet1[Internet]
  Ingress -->|"SOCKS5 по ssh -L"| Egress
  Egress -->|chatgpt, claude, etc: HTTP CONNECT by domain| IPRoyal
  Egress -->|other| Inet2[Internet]
```

## Зачем

IPRoyal отвечает `connection not allowed by ruleset` (SOCKS5) и `403` (HTTP) на CONNECT по IP для части адресов Cloudflare (в том числе `chatgpt.com`). CONNECT по имени хоста проходит. Текущий split (TUN + ipset + tun2socks) всегда ходит по IP, поэтому нужна маршрутизация по домену.

## Решение

- Весь трафик — SOCKS5, без TUN: Surge на Mac (и/или браузер) → `127.0.0.1:1080` → `ssh -L` → mihomo на ingress → `ssh -L` → mihomo на egress. Клиенты передают в SOCKS5 имя хоста, поэтому правила по домену работают без прозрачного перехвата. Именно `-L` до mihomo, а не `ssh -D`: при `-D` соединения открывает sshd и правила не применяются.
- Data plane: mihomo (Clash Meta), правила по домену и CIDR, outbound в IPRoyal по `http://` с именем хоста. Sniffer с `override-destination` — страховка на случай, если клиент пришлёт голый IP.
- Control plane: сервис `rulesd` на Go, UI на HTMX, правила в `/etc/selfvpn/rules.yaml`.
- UI слушает только `127.0.0.1`, доступ с Mac через `ssh -L 8080:127.0.0.1:8080`.

Подробный план: [docs/plan.md](docs/plan.md).

## Статус

Фаза 0 (каркас): `rulesd` с дашбордом, правилами, проверкой `mihomo -t` и рендером конфига. Datapath на серверах не трогает.

Сделано:
- `internal/rules` — модель YAML (`domain`, `domain_suffix`, `ip_cidr`), валидация по роли, атомарная запись
- `internal/render` — рендер mihomo YAML: SOCKS5-вход на `127.0.0.1` для обеих ролей, правила `DOMAIN`/`DOMAIN-SUFFIX`/`IP-CIDR[6],…,no-resolve`, outbound `iproyal` = HTTP с логином, `egress` = SOCKS5 для ingress
- `internal/web` — дашборд (health, правила, добавить/удалить, default, Apply с откатом), защита от CSRF и DNS rebinding
- `cmd/rulesd` — точка входа

Область: только VPN через цепочку SSH с ответвлениями трафика на узлах. Telegram/MTProto не поддерживается и в проект не переносится.

Не сделано (следующие фазы):
- systemd-юниты для rulesd, mihomo и ssh-линков, переход ingress → egress на `ssh -L` до mihomo, `ru → direct` на ingress;
- надёжность: авто-рестарт всех звеньев, сквозная проба цепочки, fail-closed;
- портал: дашборд цепочки, проверка маршрута домена, живые соединения, история apply с откатом, auth;
- импорт `socks-cidrs.list`, снос TUN/tun2socks.

Подробно — [docs/plan.md](docs/plan.md).

Ограничение: через `ssh -L` проходит только TCP. QUIC откатывается на TCP, а UDP-звонки и игры через цепочку не идут.

## Запуск локально

```bash
go test ./...
SOCKS5_URL='socks5://USER:PASS@geo.iproyal.com:12321' \
  go run ./cmd/rulesd -role egress -rules ./rules.yaml -out ./mihomo.yaml \
  -core "$(which mihomo)"
# открыть http://127.0.0.1:8080
```

Флаги и env: `-role` (`SELFVPN_ROLE`), `-listen` (`RULESD_LISTEN`), `-rules` (`RULESD_RULES`), `-out` (`RULESD_OUT`), `-core` (`RULESD_CORE`), `-reload` (`RULESD_RELOAD_CMD`), `-socks-port` (`RULESD_SOCKS_PORT`, по умолчанию 1080), `-egress-socks` (`RULESD_EGRESS_SOCKS`). Прокси IPRoyal: `IPROYAL_URL` или `SOCKS5_URL` (как в `/etc/selfvpn/env`).

`./mihomo.yaml` после Apply содержит пароль IPRoyal; он в `.gitignore`, но лучше держать `-out` вне каталога репозитория.

## Безопасность UI

- Non-loopback адрес без `RULESD_ALLOW_REMOTE=1` не стартует. Auth пока нет, поэтому внешний адрес не открывать.
- Защита от DNS rebinding: запросы с заголовком `Host`, отличным от `localhost` / `127.0.0.0/8` / `::1`, получают 403. Дополнительные имена: `RULESD_ALLOWED_HOSTS=a,b` (нужно только вместе с `RULESD_ALLOW_REMOTE=1`).
- Защита от CSRF: POST из браузера проходит только при `Sec-Fetch-Site: same-origin` (или `Origin`, совпадающем с `Host`). Иначе любой открытый сайт мог бы отправить форму на `http://127.0.0.1:8080/apply`, пока на Mac поднят `ssh -L`. curl и скрипты без этих заголовков проходят.
- Значения правил строго проверяются, потому что подставляются в правило mihomo через запятую: домены — только ASCII (`[a-z0-9_-]` и точки, кириллица — в punycode), `.ru` и `*.ru` нормализуются в `ru`; CIDR разбирается и приводится к виду сети.
- Если reload после Apply упал, прежний конфиг возвращается атомарно и reload запускается ещё раз; если упал и он, UI прямо говорит, что mihomo может быть остановлен.
