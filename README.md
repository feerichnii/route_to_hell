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

IPRoyal отвечает `connection not allowed by ruleset` (SOCKS5) и `403` (HTTP) на CONNECT по IP для части адресов Cloudflare (в том числе `chatgpt.com`). CONNECT по имени хоста проходит. Текущий split (ipset + tun2socks) всегда ходит по IP, поэтому нужна маршрутизация по домену.

## Решение

- Data plane: mihomo (Clash Meta), правила по домену, outbound в IPRoyal по `http://` с именем хоста.

Почему mihomo, а не sing-box: egress получает трафик прозрачно, по IP. Нужно подменить destination на домен из SNI, иначе CONNECT в IPRoyal снова пойдёт по IP и получит отказ. У mihomo это `sniffer.override-destination`. В sing-box 1.13+ такой опции нет (проверено: он выбирает правило по SNI, но шлёт CONNECT по IP). Оба варианта проверены локально с логирующим прокси: mihomo отправляет `CONNECT chatgpt.com:443`.
- Control plane: сервис `rulesd` на Go, UI на HTMX, правила в `/etc/selfvpn/rules.yaml`.
- UI слушает только `127.0.0.1`, доступ с Mac через `ssh -L 8080:127.0.0.1:8080`.
- Клиент: Surge на Mac (и/или браузер) → SOCKS5 `127.0.0.1:1080` → `ssh -L` до SOCKS-входа mihomo на ingress → `ssh -L` до mihomo на egress. Важно: именно `-L` до mihomo, а не `ssh -D`, иначе соединения открывает sshd и правила не применяются. Подробно — [docs/plan.md](docs/plan.md#клиентский-путь-surge-и-браузер-через-socks).
- Существующие SSH-линки, TUN, telemt и tun2socks остаются; новое ставится рядом и заменяет старое поэтапно.

Подробный план: [docs/plan.md](docs/plan.md).

## Статус

Фаза 0 (каркас): `rulesd` с дашбордом, правилами, проверкой `mihomo -t` и рендером конфига. Datapath на серверах не трогает.

Сделано:
- `internal/rules` — модель YAML, валидация по роли, атомарная запись
- `internal/render` — рендер mihomo YAML (правила по домену, sniffer с override-destination, outbound `iproyal` = HTTP с логином, `egress` = SOCKS5 для ingress)
- `internal/web` — дашборд (health, правила, добавить/удалить, default, Apply с откатом)
- `cmd/rulesd` — точка входа

Не сделано (следующие фазы): установка mihomo и сервис на egress, прозрачный редирект (iptables REDIRECT на `redir-port` для адресов AI, метка `routing-mark` против петли), перенос ChatGPT из `socks-cidrs.list`, `*.ru` на ingress, auth для UI.

## Запуск локально

```bash
go test ./...
SOCKS5_URL='socks5://USER:PASS@geo.iproyal.com:12321' \
  go run ./cmd/rulesd -role egress -rules ./rules.yaml -out ./mihomo.yaml \
  -core "$(which mihomo)"
# открыть http://127.0.0.1:8080
```

Флаги и env: `-role` (`SELFVPN_ROLE`), `-listen` (`RULESD_LISTEN`), `-rules` (`RULESD_RULES`), `-out` (`RULESD_OUT`), `-core` (`RULESD_CORE`), `-reload` (`RULESD_RELOAD_CMD`), `-egress-socks` (`RULESD_EGRESS_SOCKS`). Прокси IPRoyal: `IPROYAL_URL` или `SOCKS5_URL` (как в `/etc/selfvpn/env`).

`./mihomo.yaml` после Apply содержит пароль IPRoyal; он в `.gitignore`, но лучше держать `-out` вне каталога репозитория.

## Безопасность UI

- Non-loopback адрес без `RULESD_ALLOW_REMOTE=1` не стартует. Auth пока нет, поэтому внешний адрес не открывать.
- Защита от DNS rebinding: запросы с заголовком `Host`, отличным от `localhost` / `127.0.0.0/8` / `::1`, получают 403. Дополнительные имена: `RULESD_ALLOWED_HOSTS=a,b` (нужно только вместе с `RULESD_ALLOW_REMOTE=1`).
- Защита от CSRF: POST из браузера проходит только при `Sec-Fetch-Site: same-origin` (или `Origin`, совпадающем с `Host`). Иначе любой открытый сайт мог бы отправить форму на `http://127.0.0.1:8080/apply`, пока на Mac поднят `ssh -L`. curl и скрипты без этих заголовков проходят.
- Значения правил — только ASCII-домены (`[a-z0-9_-]` и точки, кириллица — в punycode): строка подставляется в правило mihomo через запятую. `.ru` и `*.ru` нормализуются в `ru`.
- Если reload после Apply упал, прежний конфиг возвращается атомарно и reload запускается ещё раз; если упал и он, UI прямо говорит, что mihomo может быть остановлен.
