# route_to_hell

Приложение с web UI для правил маршрутизации на ingress и egress. Один код, роль задаётся конфигом (`role: ingress` или `role: egress`).

![scheme](docs/scheme.png)

```mermaid
flowchart LR
  Mac[Mac] -->|SSH SOCKS| Ingress
  Ingress -->|"*.ru"| Inet1[Internet]
  Ingress -->|SSH tunnel| Egress
  Egress -->|chatgpt, claude, etc: HTTP CONNECT by domain| IPRoyal
  Egress -->|other| Inet2[Internet]
```

## Зачем

IPRoyal отвечает `connection not allowed by ruleset` (SOCKS5) и `403` (HTTP) на CONNECT по IP для части адресов Cloudflare (в том числе `chatgpt.com`). CONNECT по имени хоста проходит. Текущий split (ipset + tun2socks) всегда ходит по IP, поэтому нужна маршрутизация по домену.

## Решение

- Data plane: sing-box, правила по домену, outbound в IPRoyal по `http://` с именем хоста.
- Control plane: сервис `rulesd` на Go, UI на HTMX, правила в `/etc/selfvpn/rules.yaml`.
- UI слушает только `127.0.0.1`, доступ с Mac через `ssh -L 8080:127.0.0.1:8080`.
- Существующие SSH-линки, TUN, telemt и tun2socks остаются; новое ставится рядом и заменяет старое поэтапно.

Подробный план: [docs/plan.md](docs/plan.md).

## Статус

Фаза 0 (каркас): `rulesd` с дашбордом, правилами, проверкой `sing-box check` и рендером конфига. Datapath на серверах не трогает.

Сделано:
- `internal/rules` — модель YAML, валидация по роли, атомарная запись
- `internal/render` — рендер sing-box JSON (правила по домену, outbound `iproyal` = HTTP с логином, `egress` = SOCKS5 для ingress)
- `internal/web` — дашборд (health, правила, добавить/удалить, default, Apply с откатом)
- `cmd/rulesd` — точка входа

Не сделано (следующие фазы): sing-box inbound/сервис на egress, перенос ChatGPT из `socks-cidrs.list`, `*.ru` на ingress, auth для UI.

## Запуск локально

```bash
go test ./...
SOCKS5_URL='socks5://USER:PASS@geo.iproyal.com:12321' \
  go run ./cmd/rulesd -role egress -rules ./rules.yaml -out ./sing-box.json \
  -singbox "$(which sing-box)"
# открыть http://127.0.0.1:8080
```

Флаги и env: `-role` (`SELFVPN_ROLE`), `-listen` (`RULESD_LISTEN`), `-rules` (`RULESD_RULES`), `-out` (`RULESD_OUT`), `-singbox` (`RULESD_SINGBOX`), `-reload` (`RULESD_RELOAD_CMD`), `-egress-socks` (`RULESD_EGRESS_SOCKS`). Прокси IPRoyal: `IPROYAL_URL` или `SOCKS5_URL` (как в `/etc/selfvpn/env`).

Non-loopback адрес без `RULESD_ALLOW_REMOTE=1` не стартует. Auth пока нет, поэтому внешний адрес не открывать.
