import i18n from 'i18next'
import { initReactI18next } from 'react-i18next'
import en from './locales/en'
import fa from './locales/fa'

export const LOCALES = ['en', 'fa'] as const
export type AppLocale = (typeof LOCALES)[number]

export const LOCALE_DIR: Record<AppLocale, 'ltr' | 'rtl'> = {
  en: 'ltr',
  fa: 'rtl',
}

/**
 * i18next is initialized eagerly with both bundles (they are small); the
 * active language is driven by the persisted UI store — App applies language,
 * `lang`/`dir` attributes in an effect so there is exactly one source of
 * truth. Namespaces are flat key groups per screen area to keep the Phase 9
 * translation-completeness check trivial.
 */
void i18n.use(initReactI18next).init({
  resources: { en: { translation: en }, fa: { translation: fa } },
  lng: 'en',
  fallbackLng: 'en',
  interpolation: { escapeValue: false },
  returnNull: false,
})

export default i18n
