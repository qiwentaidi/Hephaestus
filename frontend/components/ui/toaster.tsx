'use client'

import { useEffect, useEffectEvent, useState } from 'react'
import { CheckCircle2, Loader2, X, XCircle } from 'lucide-react'
import { resolveValue, useToaster, type Toast } from 'react-hot-toast'
import toast from '@/lib/toast'
import './toaster.css'

const icons = {
  success: <CheckCircle2 className="text-primary" />,
  error: <XCircle className="text-destructive" />,
  loading: <Loader2 className="text-primary motion-safe:animate-spin" />,
  blank: null,
  custom: null,
}

function ToastCard({ item }: { item: Toast }) {
  const content = resolveValue(item.message, item)
  if (item.type === 'custom') return content
  const lines = typeof content === 'string' ? content.split('\n') : []
  const icon = item.icon ?? icons[item.type]
  return (
    <div className={`app-toast ${item.className ?? ''}`} style={item.style}>
      {icon && <div className="app-toast-icon" aria-hidden>{icon}</div>}
      <div className="app-toast-message" {...item.ariaProps}>
        {lines.length > 1 && lines[0] ? (
          <><strong>{lines[0]}</strong><span>{lines.slice(1).join('\n')}</span></>
        ) : content}
      </div>
      {item.type !== 'loading' && (
        <button type="button" aria-label="Close" onClick={() => toast.dismiss(item.id)}>
          <X size={15} />
        </button>
      )}
    </div>
  )
}

export function AppToaster() {
  const { toasts, handlers } = useToaster({
    duration: 3500,
    removeDelay: 160,
    success: { duration: 2000 },
    error: { duration: 5000 },
    loading: { duration: Infinity },
  })
  const [hover, setHover] = useState(false)
  const [focus, setFocus] = useState(false)
  const active = toasts.filter(t => t.visible)
  const expanded = active.length > 0 && (hover || focus)
  const resume = useEffectEvent(() => handlers.endPause())
  const { startPause } = handlers

  useEffect(() => {
    if (!expanded) return
    startPause()
    return () => resume()
  }, [expanded, startPause])

  return (
    <div
      data-rht-toaster=""
      className="app-toast-stack"
      data-expanded={expanded}
      tabIndex={active.length > 1 ? 0 : undefined}
      role="region"
      aria-label="Notifications"
      onMouseEnter={() => setHover(true)}
      onMouseLeave={() => setHover(false)}
      onFocus={() => setFocus(true)}
      onBlur={event => {
        if (!event.currentTarget.contains(event.relatedTarget)) setFocus(false)
      }}
    >
      {toasts.map(item => {
        const depth = active.indexOf(item)
        return (
          <div key={item.id} className="app-toast-layer" data-depth={depth}
            inert={!item.visible || (!expanded && depth > 0)}>
            <ToastCard item={item} />
          </div>
        )
      })}
    </div>
  )
}

export { toast, toast as toastUtils }
