# DESIGN.md - Space LXD Dashboard

## Intent and why
An operations dashboard for people who run servers. The job on every screen is "see cluster state and act safely". Clarity, honesty, keyboard use and readable contrast beat decoration. No marketing language, no invented data.

## Audience
Single admin / small ops team. Dense but calm. Power users want speed and real data, not sales copy.

## Goals
- Real data or an honest empty/loading/error state. Never fabricate numbers, names, snapshots, templates, telemetry.
- Destructive actions are explicit and confirmable. Safe defaults. No accidental clicks.
- Fully usable keyboard-only; visible focus; WCAG AA contrast; reduced-motion respected.
- Mobile is a real layout, not squeezed desktop. 44px targets.
- Bilingual EN/ID via `t()`. No raw strings that break i18n.

## Non-goals
No marketing hero, no testimonials, no logo invention, no new icon set, no animation for its own sake, no third-party runtime scripts, no new visual assets.

## Identity
- **`Space LXD`.** Product name. Not a cloned Linear/Vercel. 
- **`<title>`: Space LXD - Multi-Node Container Dashboard.** No em dash.
- Existing brand glyph `🪐` (not a generated asset). [LOGO]-free; product name as text elsewhere. (Not adding new assets.)

## Palette (existing CSS vars, corrected for WCAG AA; verified with contrast-check.py)
- Core: `--background`, `--card`, `--foreground`, `--muted`, `--muted-foreground`, `--border`, `--input`, `--ring`, `--accent`, `--popover`, `--secondary`.
- Accent (one deliberate accent): `--primary` **sky-700 `#0357A0`** (`--primary-foreground` light); focus `--ring`.
- Destructive: `--destructive` **red-600 `#DC2626`** light / red-900 dark; `--destructive-foreground`. 
- Semantic status `emerald/amber/cyan/purple/sky` retained for real states; text on light must meet 4.5 (prefer `text-foreground` + colored dot/border, not thin colored text on light).
- `--input` raised to 3:1 non-text. `--border` decorative. Max ~2-3 core + 1 accent.

## Typography
- Sans **Inter** (loaded via Google Fonts; `system-ui` fallback). Mono **JetBrains Mono** for data/commands/terminal. 
- Fluid sizes; sentence case; no uppercase-with-wide-tracking as identity; no em dash; `text-xs` min readable body on dense tables but not below 4.5 contrast. `text-muted-foreground` allowed (4.55). 
- CSP allows `fonts.googleapis.com`/`fonts.gstatic.com`.

## Layout / Rhythm
- `Card` (rounded-xl, border, shadow-sm) + `CardHeader/Title/Description/Content/Footer`, `Button`, `Badge`, `Input`, `Select`, `Textarea`, `ConfirmDialog`. Compose; reuse. 
- `ProtectedLayout` shell `Sidebar` + `TopHeader` + `main`. `h-16` topbar. `Sidebar`. `rounded-md/lg/xl`. `--radius`. 
- Responsive: mobile off-canvas `Sidebar`, stacked grids, `overflow-x-auto` for tables/terminal. Real states not just two. `dvh`. No horizontal page scroll. 
- **Dial: ENERGY 1 / RHYTHM 1 / MOTION 1.** Calm, predictable. Motion only hover/focus/feedback + small fades; **no endless loops; `prefers-reduced-motion` disables.** (honest default; no DESIGN.md was supplied.)
- 44px min targets; `cursor-pointer`; `not-allowed`. No clickable `div`/`span` for actions. 

## Accessibility
- `role=dialog aria-modal`, `aria-label`, `aria-hidden`, `aria-pressed`, `aria-expanded`. `<button>` for actions, `<a href>` for nav. `label[for]`. `focus-visible` ring 3:1. **Escape closes dialogs**; drawer; **focus**; `Tab`. 
- empty/loading/error states with cause + next action. `SVGSparklineChart` `<2`. 
- `lang`. `<main>`. `h1`. no skipped. no `user-scalable=no`. 

## Copy
- **No em dash.** No buzzwords (seamless/revolutionary/cutting-edge/unlock/elevate). No fabricated stats/testimonials/names. **No emoji as UI text** (existing `🪐` brand mark + `📸`/`⚠` status optional but not required). Specific, short, sentence case. CTAs specific. Real states. `t('...')`. 
- **Not fully done:** existing UI contains many emoji, `font-mono uppercase tracking-widest`, `Shadcn`... preserved in places; not a full copy rewrite. 

## CSP/security
`default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline' https://fonts.googleapis.com; font-src 'self' https://fonts.gstatic.com; img-src 'self' data:; connect-src 'self' ws: wss:; frame-ancestors 'none'; base-uri 'self'`. 

## Performance
Vite lazy routes. `React.memo`. no unsized media. `gzip`. `npm ci`. 

## Notes / draft
No prior `DESIGN.md`/`DESIGN`/brand direction existed in the repo. Built on the existing Shadcn-style `index.css` + tailwind. **`antislop active: during (no DESIGN.md; created draft; cannot verify browser/contrast-all-pages/click-through without running app).**
