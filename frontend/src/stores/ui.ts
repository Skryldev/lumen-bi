import { create } from 'zustand'
import { persist } from 'zustand/middleware'

export type Theme = 'light' | 'dark' | 'system'
export type Locale = 'en' | 'fa'

interface UiState {
  theme: Theme
  locale: Locale
  sidebarCollapsed: boolean
  setTheme: (theme: Theme) => void
  setLocale: (locale: Locale) => void
  toggleSidebar: () => void
  setSidebarCollapsed: (collapsed: boolean) => void
}

/**
 * UI preferences, persisted to localStorage. Theme resolution
 * (system → light/dark) and the `dir`/`lang` attributes are applied by
 * effects in App; the store only holds user intent.
 */
export const useUiStore = create<UiState>()(
  persist(
    (set) => ({
      theme: 'system',
      locale: 'en',
      sidebarCollapsed: false,
      setTheme: (theme) => set({ theme }),
      setLocale: (locale) => set({ locale }),
      toggleSidebar: () => set((s) => ({ sidebarCollapsed: !s.sidebarCollapsed })),
      setSidebarCollapsed: (sidebarCollapsed) => set({ sidebarCollapsed }),
    }),
    { name: 'lumen-ui' },
  ),
)

/** Resolve a theme intent against the OS preference. */
export function resolveTheme(theme: Theme, prefersDark: boolean): 'light' | 'dark' {
  if (theme === 'system') return prefersDark ? 'dark' : 'light'
  return theme
}
