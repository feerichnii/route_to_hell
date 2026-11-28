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
  Mac[Mac] -->|SSH SOCKS| Ingress
  Ingress -->|"*.ru"| Inet1[Internet]
  Ingress -->|SSH tunnel| Egress
  Egress -->|chatgpt claude etc HTTP by domain| IPRoyal
  Egress -->|other| Inet2[Internet]
```

Сейчас: relay гонит почти всё на egress; split на egress — **ipset + tun2socks по IP** ([`roles/egress/socks-cidrs.list`](roles/egress/socks-cidrs.list), [`tun2socks`](roles/egress/bin/selfvpn-tun2socks)). Это не умеет `CONNECT chatgpt.com` — только `CONNECT <ip>`, из‑за чего IPRoyal режет ChatGPT.

## Решение (зафиксировано)

- **Один бинарь / один стек**, роль задаётся конфигом: `ingress` | `egress`.
- **Data plane:** [mihomo](https://github.com/MetaCubeX/mihomo) с правилами **по домену** и `sniffer.override-destination`; outbound в IPRoyal — **`http://`** (CONNECT с hostname). Остальной трафик — `direct`. (sing-box отвергнут: в 1.13+ нет подмены destination на sniffed-домен, CONNECT уходит по IP.)
- **Control plane:** лёгкий web UI + API на каждой ноде (Go или Python FastAPI — дефолт **Go**, один static UI).
- **Правила** в YAML на диске (`/etc/selfvpn/rules.yaml`), UI только редактирует и делает `apply` (reload mihomo / regenerate config). Без «магии» в iptables руками из браузера.
- **UI bind:** только `127.0.0.1` + доступ с Mac через `ssh -L` (токен в заголовке). Не светить в интернет.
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
- Поднять mihomo на egress: `redir-port` на 127.0.0.1, iptables REDIRECT (PREROUTING с tun и OUTPUT) только для ipset с адресами AI; сокеты mihomo с `routing-mark`, исключённой из REDIRECT, чтобы не было петли.
- Вынести OpenAI/Claude из [`socks-cidrs.list`](roles/egress/socks-cidrs.list) в rules → `iproyal-http`.
- Проверка: `chatgpt.com` даёт 200 через cascade; Claude/Cursor/Office не регрессируют.
- Rollback: unit stop + вернуть хосты в socks-cidrs + restart tun2socks (скрипт как раньше).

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
