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

Только дизайн, кода пока нет.
