'use client'

import { useEffect } from 'react'
import { GlassRefraction } from './GlassRefraction'
import {
  ThemeProvider as NextThemesProvider,
  useTheme,
  type ThemeProviderProps,
} from 'next-themes'

function LegacyThemeMigration() {
  const { theme, setTheme } = useTheme()

  useEffect(() => {
    if (theme === 'cobalt') {
      setTheme('dark')
    } else if (theme === 'qinglan-light') {
      setTheme('paper-ink')
    }
  }, [theme, setTheme])

  return null
}

export function ThemeProvider({ children, ...props }: ThemeProviderProps) {
  return (
    <NextThemesProvider {...props}>
      <LegacyThemeMigration />
      <GlassRefraction />
      {children}
    </NextThemesProvider>
  )
}
