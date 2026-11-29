# Project memory

## Product intent & audience

- **route_to_hell** — web portal for managing proxy/routing rules backed by `mihomo` (Clash-compatible).
- Operator-facing tool: manage rules, view health, apply config changes.
- Integrates with **IPRoyal** proxy service; supports rule outcomes like `iproyal`, `direct`.
- Backend daemon: `rulesd`; config validation via `mihomo -t`; live reload after apply.

## Brand personality & voice

- Technical, concise, operator-oriented.
- User communicates in Russian; UI labels and assistant responses in Russian.

## Visual design & UX direction

- **Source of truth for styles**: `internal/web/templates/index.html` — all CSS lives in a `<style>` block within this template. No separate CSS file exists.
- **`preview.html`** (project root): static copy of same layout with sample data for visual review only; not authoritative, non-interactive.
- **Top panel**: dark, sticky; project name, role badge (blue, e.g. `egress`), config paths, last apply time, blue «Применить» button on the right.
- **Flash messages**: colored banners (red = error), dismissible with ×.
- **Health section**: card grid; status dots — green (ok), red blinking (error), yellow (warning). ~5 checks: file rules, IPRoyal, render mihomo, `mihomo -t`, reload.
- **Rules table**: domain rules with colored outcome tags (yellow `iproyal`, green `direct`); CIDR rules supported. Row hover highlight; red «Удалить» button appears on hover.
- **Add-rule form** + default-outcome selector at bottom of page.
- Dark theme throughout; mobile/responsive layout implemented.

## Decisions, constraints & rationale

- All CSS embedded in Go template `internal/web/templates/index.html` — intentional single-file approach, no separate CSS file.
- No browser/screenshot capability in this environment → `preview.html` with sample data for visual review.
- `preview.html` is disposable; after template changes it can be regenerated or removed.

## Open questions & assumptions

- Full tech stack beyond Go templates not yet confirmed.
- Color palette / design tokens not explicitly defined beyond described component colors.
- Authentication and role system details (beyond `egress` badge) not yet explored.
- Rule schema completeness (all supported outcomes, match types) not fully documented.