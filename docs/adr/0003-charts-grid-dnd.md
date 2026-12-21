# ADR-0003: Chart engine, dashboard grid and drag-and-drop libraries

- Status: accepted
- Date: 2026-12-11
- Deciders: Principal engineer

## Context

The MVP needs 8 visualization types, a drag/resize dashboard grid, and
draggable field pickers — all RTL-aware and themeable. Recharts lacks
heatmap-grade performance, interaction depth and RTL support.

## Decision

- **Charts: Apache ECharts** (`echarts`) behind a thin typed React wrapper.
  One engine for all 8 viz types; themes generated from the design tokens
  (light/dark, RTL mirroring, Jalali time axes). Pivot table is a custom
  component on TanStack Table, not a chart.
- **Dashboard canvas: `react-grid-layout`** (12-column responsive grid,
  drag/resize, collision handling).
- **Everything else draggable: `dnd-kit`** (field tree → drop zones, filter
  reordering, pivot row/column arrangement, sidebar lists) — its keyboard
  sensor is mandatory for a11y.

## Consequences

- ECharts is tree-shaken per chart type to keep the bundle sane (Phase 9).
- The wrapper owns ECharts instance lifecycle (init/resize/dispose) so no
  feature code touches the raw library.
- Two drag libraries is accepted: RGL is grid-specialized, dnd-kit is
  accessible and list-oriented.
