import { useEffect } from 'react'
import { useUiStore, resolveTheme } from '@/stores/ui'
import i18n, { LOCALE_DIR } from '@/i18n'

/**
 * Applies theme and locale to <html> as the single side-effect point:
 * - theme class (.light/.dark) + persisted preference + OS sync
 * - lang/dir attributes from the active locale (RTL for fa) + i18n language
 * Run after mount; index.html's inline script covers first paint (no flash).
 */
export function useApplyPreferences(): void {
  const theme = useUiStore((s) => s.theme)
  const locale = useUiStore((s) => s.locale)

  useEffect(() => {
    const media = window.matchMedia('(prefers-color-scheme: dark)')
    const apply = () => {
      const resolved = resolveTheme(useUiStore.getState().theme, media.matches)
      const root = document.documentElement
      root.classList.toggle('dark', resolved === 'dark')
      root.classList.toggle('light', resolved === 'light')
    }
    apply()
    media.addEventListener('change', apply)
    return () => media.removeEventListener('change', apply)
  }, [theme])

  useEffect(() => {
    void i18n.changeLanguage(locale)
    const root = document.documentElement
    root.lang = locale
    root.dir = LOCALE_DIR[locale]
  }, [locale])
}
