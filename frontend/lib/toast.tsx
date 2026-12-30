'use client'

import toast, { type ToastOptions as Options } from 'react-hot-toast'
import { AlertTriangle, Info } from 'lucide-react'

export interface ToastOptions extends Options {
  title?: string
  message?: string
}

function notification(type: 'success' | 'error' | 'loading' | 'warning' | 'info') {
  return (input: string | ToastOptions, options?: Options) => {
    const { title, message, ...defaults } = typeof input === 'string' ? { message: input } : input
    const settings = { ...defaults, ...options }
    // Concurrent jobs need independent handles even when their labels match.
    if (type !== 'loading' && !settings.id) {
      settings.id = JSON.stringify([type, title, message])
    }
    const content = title ? (
      <>
        <strong>{title}</strong>
        {message && <span>{message}</span>}
      </>
    ) : message ?? ''

    if (type === 'warning' || type === 'info') {
      const icon = type === 'warning' ? <AlertTriangle className="text-amber-500" /> : <Info className="text-primary" />
      return toast(content, { icon, ...settings })
    }
    return toast[type](content, settings)
  }
}

const toastWithExtras = {
  ...toast,
  success: notification('success'),
  error: notification('error'),
  loading: notification('loading'),
  warning: notification('warning'),
  info: notification('info'),
}

export default toastWithExtras
