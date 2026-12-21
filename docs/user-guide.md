# Lumen BI — User Guide

## Roles

| Role | Can do |
| --- | --- |
| **Admin** | Everything: users, data sources, semantic models, all content, share-link management, audit log, settings |
| **Editor** | Explore data, create/edit/delete own charts and dashboards, share own dashboards |
| **Viewer** | View dashboards and workspace charts, use dashboard filters, export |

## First run (Admin)

1. Open the app — the Setup Wizard creates the first Admin (no default
   credentials exist).
2. **Data Sources → Add**: host, port, database, user, password. Use a
   READ-ONLY role — the connection test warns if the role can write.
3. **Introspect** to discover tables, columns, PKs, FKs and row estimates.
4. **Semantic Models → Generate draft** — one model per table with dimensions,
   row-count and sum measures, and joins from foreign keys.
5. Review labels (English + Persian), hide what users shouldn't query, add
   derived measures like `total_cents_sum / row_count` (arithmetic over other
   measures), then **Publish**. Publishing is versioned; re-publish bumps the
   version and clears cached results.

## Building charts (Editor)

1. **Explore**: pick a data source and model, then add measures (Sum of
   total_cents), dimensions (status), optional time grains (placed_at by
   month), filters and sort. The sentence strip above the preview always
   shows your query in plain language.
2. Run. The chart auto-picks a type; switch between bar, line, area, pie,
   donut, scatter, KPI and table; tweak stacking, smoothing, top-N in viz
   settings.
3. **Save as Chart** (private by default; workspace shares it with all
   editors). Saved charts appear in **Charts**.

## Dashboards

- **Dashboards → New**, then open it and toggle **Edit**.
- Add chart cards (pick saved charts) and text cards; drag and resize in the
  grid; Save layout (concurrent edits are detected — reload and reapply).
- **Global filters** (date range, dimension selects) re-run affected cards
  together; **cross-filtering**: click a bar or pie slice to filter the other
  cards by that value; remove chips to clear; unlink a card in edit mode to
  opt it out.
- **Share**: creates a public link (optional expiry). The token is shown
  once; revoke any time. Anyone with the link sees that dashboard only.

## Shortcuts

`g d` dashboards · `g c` charts · `g h` home · `?` cheat sheet.

## Keyboard & accessibility

Full tab order, visible focus rings, Esc closes dialogs, dnd-kit keyboard
sensors in builders, reduced-motion respected. Persian UI is fully RTL with
Jalali dates (digits stay Latin).
