import { createContext } from 'react'

export const SettingsBackContext = createContext<(() => void) | null>(null)
