'use client'

import {
  createContext,
  useContext,
  useState,
  useEffect,
  useCallback,
  useSyncExternalStore,
  ReactNode,
} from 'react'
import { persistDesktopConfigItems } from '@/lib/api'
import {
  DEFAULT_LANGUAGE,
  defaultLocale,
  loadLocale,
  type Language,
  type Locale,
} from './locales'

export type { Language, Locale }

interface I18nContextType {
  language: Language
  setLanguage: (lang: Language) => void
  t: Locale
}

const I18nContext = createContext<I18nContextType | undefined>(undefined)

const STORAGE_KEY = 'hephaestus_language'

function isLanguage(value: string | null): value is Language {
  return value === 'zh' || value === 'en'
}

export function I18nProvider({ children }: { children: ReactNode }) {
  const mounted = useSyncExternalStore(
    useCallback(() => () => {}, []),
    () => true,
    () => false,
  )
  const [language, setLanguageState] = useState<Language>(() => {
    if (typeof window === 'undefined') {
      return DEFAULT_LANGUAGE
    }
    const stored = window.localStorage.getItem(STORAGE_KEY)
    return isLanguage(stored) ? stored : DEFAULT_LANGUAGE
  })
  // 当前已就绪的语言包。非默认语言是异步加载的，加载完成前沿用默认语言，
  // 保证 `t` 始终可用，同时不让首屏为其它语言买单。
  const [loaded, setLoaded] = useState<{ language: Language; locale: Locale }>({
    language: DEFAULT_LANGUAGE,
    locale: defaultLocale,
  })

  useEffect(() => {
    const syncLanguageFromStorage = (value = localStorage.getItem(STORAGE_KEY)) => {
      if (isLanguage(value)) {
        setLanguageState(value)
      }
    }

    const handleStorage = (event: StorageEvent) => {
      if (event.key === null || event.key === STORAGE_KEY) {
        syncLanguageFromStorage(event.newValue)
      }
    }

    const handleDesktopStorageUpdated = (event: Event) => {
      const items = (event as CustomEvent<{ items?: Record<string, string> }>).detail?.items
      syncLanguageFromStorage(items?.[STORAGE_KEY] ?? localStorage.getItem(STORAGE_KEY))
    }

    window.addEventListener('storage', handleStorage)
    window.addEventListener('hephaestus:desktop-storage-restored', handleDesktopStorageUpdated)
    window.addEventListener('hephaestus:desktop-storage-updated', handleDesktopStorageUpdated)
    return () => {
      window.removeEventListener('storage', handleStorage)
      window.removeEventListener('hephaestus:desktop-storage-restored', handleDesktopStorageUpdated)
      window.removeEventListener('hephaestus:desktop-storage-updated', handleDesktopStorageUpdated)
    }
  }, [])

  // 语言切换后加载对应语言包；默认语言随主包引入，无需异步加载。加载失败时
  // 保留默认语言，界面不会空掉。
  useEffect(() => {
    if (language === DEFAULT_LANGUAGE || loaded.language === language) {
      return
    }

    let cancelled = false
    void loadLocale(language).then((locale) => {
      if (!cancelled) {
        setLoaded({ language, locale })
      }
    })
    return () => {
      cancelled = true
    }
  }, [language, loaded.language])

  // 更新 html lang 属性
  useEffect(() => {
    if (mounted) {
      document.documentElement.lang = language === 'zh' ? 'zh-CN' : 'en'
    }
  }, [language, mounted])

  const setLanguage = useCallback((lang: Language) => {
    setLanguageState(lang)
    localStorage.setItem(STORAGE_KEY, lang)
    void persistDesktopConfigItems({ [STORAGE_KEY]: lang })
  }, [])

  // 未挂载（SSR 与 hydration）以及语言包未就绪时，统一使用默认语言。
  const t = mounted && loaded.language === language ? loaded.locale : defaultLocale

  if (!mounted) {
    return (
      <I18nContext.Provider value={{ language: DEFAULT_LANGUAGE, setLanguage, t }}>
        {children}
      </I18nContext.Provider>
    )
  }

  return (
    <I18nContext.Provider value={{ language, setLanguage, t }}>
      {children}
    </I18nContext.Provider>
  )
}

export function useI18n() {
  const context = useContext(I18nContext)
  if (context === undefined) {
    throw new Error('useI18n must be used within a I18nProvider')
  }
  return context
}
