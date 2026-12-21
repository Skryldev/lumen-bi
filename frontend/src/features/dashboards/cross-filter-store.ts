import { create } from 'zustand'

/**
 * Cross-filtering chips shared by every card of the open dashboard. Clicking
 * a chart element adds a {field, value} chip; other cards merge it into their
 * spec before running (cards may opt out via overrides.ignoreCrossFilter).
 * Session-local on purpose — nothing here is persisted.
 */

export interface CrossFilterChip {
  /** Spec field name (e.g. "status"). */
  field: string
  /** Category value clicked in a chart (always a display string). */
  value: string
}

interface CrossFilterState {
  chips: CrossFilterChip[]
  /** Add a chip, replacing any existing chip for the same field. */
  applyChip: (chip: CrossFilterChip) => void
  removeChip: (field: string) => void
  clearChips: () => void
}

export const useCrossFilterStore = create<CrossFilterState>()((set) => ({
  chips: [],
  applyChip: (chip) =>
    set((state) => ({
      chips: [...state.chips.filter((existing) => existing.field !== chip.field), chip],
    })),
  removeChip: (field) =>
    set((state) => ({ chips: state.chips.filter((chip) => chip.field !== field) })),
  clearChips: () => set({ chips: [] }),
}))
