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

- **Top panel**: dark, sticky; shows project name, role badge (blue, e.g. `egress`), config paths, last apply time, blue «Применить» button on the right.
- **Flash messages**: colored banners (red = error), dismissible with ×.
- **Health section**: card grid; status dots — green (ok), red blinking (error), yellow (warning). ~5 checks: file rules, IPRoyal, render mihomo, `mihomo -t`, reload.
- **Rules table**: domain rules with colored outcome tags (yellow `iproyal`, green `direct`); CIDR rules supported. Row hover highlight; red «Удалить» button appears on hover.
- **Add-rule form** + default-outcome selector at bottom of page.
- Static `preview.html` in project root used for visual preview (non-functional buttons, sample data).

## Decisions, constraints & rationale

- No browser/screenshot capability in this environment → static `preview.html` with sample data for visual review.
- Preview is non-interactive (buttons don't submit); live portal served by `rulesd` has same layout with real data.

## Open questions & assumptions

- Full tech stack (frontend framework, templating engine) not yet confirmed.
- Color palette / design tokens not explicitly defined beyond described component colors.
- Authentication and role system details (beyond `egress` badge) not yet explored.
- Rule schema completeness (all supported outcomes, match types) not fully documented.