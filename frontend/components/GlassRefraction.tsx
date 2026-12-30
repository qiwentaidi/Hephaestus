'use client'

import { useEffect, useRef } from 'react'
import { useTheme } from 'next-themes'

const surfaces = [
  '[data-slot="dropdown-menu-content"]',
  '[data-slot="context-menu-content"]',
  '[data-slot="popover-content"]',
  '[data-slot="select-content"]',
  '[data-slot="dialog-content"]',
  '[data-slot="ai-workbench-composer-shell"]',
  '.app-toast',
].join(',')

// Red and green encode the horizontal and vertical sampling offsets.
// Keep the centre neutral and bend only the outer rim toward the interior.
function rimMap() {
  const canvas = document.createElement('canvas')
  const size = 128
  canvas.width = canvas.height = size
  const context = canvas.getContext('2d')
  if (!context) return
  const pixels = context.createImageData(size, size)
  const offset = (i: number) => {
    const distance = Math.min(i, size - 1 - i)
    const bend = Math.max(0, 1 - distance / 12) ** 2
    return 128 + (i < size / 2 ? 127 : -127) * bend
  }
  for (let y = 0; y < size; y++) {
    for (let x = 0; x < size; x++) {
      const index = 4 * (y * size + x)
      pixels.data[index] = offset(x)
      pixels.data[index + 1] = offset(y)
      pixels.data[index + 3] = 255
    }
  }
  context.putImageData(pixels, 0, 0)
  return canvas.toDataURL()
}

export function GlassRefraction() {
  const { resolvedTheme } = useTheme()
  const map = useRef<SVGFEImageElement>(null)
  const lens = useRef<SVGFEDisplacementMapElement>(null)

  useEffect(() => {
    if (resolvedTheme !== 'glass') return
    const disabled = matchMedia('(any-hover: none), (prefers-reduced-motion: reduce), (prefers-reduced-transparency: reduce)')
    const supportsLens = CSS.supports('backdrop-filter', 'blur(1px) url(#glass-rim)')
    let frame = 0
    let current: HTMLElement | null = null
    function clear() {
      cancelAnimationFrame(frame)
      current?.removeEventListener('pointermove', move)
      current?.removeEventListener('pointerleave', clear)
      current?.style.removeProperty('--glass-light')
      current?.style.removeProperty('--glass-lens')
      current = null
    }
    function enter(event: PointerEvent) {
      if (disabled.matches || event.pointerType === 'touch') return
      const target = event.target instanceof Element ? event.target.closest<HTMLElement>(surfaces) : null
      if (target === current) return
      clear()
      if (!target) return
      if (supportsLens && map.current && !map.current.hasAttribute('href')) {
        const url = rimMap()
        if (url) map.current.setAttribute('href', url)
      }
      current = target
      target.addEventListener('pointermove', move)
      target.addEventListener('pointerleave', clear)
      move(event)
    }

    function move(event: PointerEvent) {
      const target = current
      if (!target) return
      cancelAnimationFrame(frame)
      frame = requestAnimationFrame(() => {
        const rect = target.getBoundingClientRect()
        const x = event.clientX - rect.left
        const y = event.clientY - rect.top
        const edge = Math.min(x, rect.width - x, y, rect.height - y)
        target.style.setProperty('--glass-light', `radial-gradient(120px circle at ${Math.round(x)}px ${Math.round(y)}px, rgb(255 255 255 / .95), rgb(255 255 255 / .45) 40%, transparent)`)
        if (!lens.current || !map.current?.hasAttribute('href')) return
        lens.current.setAttribute('scale', String(Math.round(6 + 10 * Math.max(0, 1 - edge / 56))))
        target.style.setProperty('--glass-lens', 'url(#glass-rim)')
      })
    }
    document.addEventListener('pointerover', enter)
    disabled.addEventListener('change', clear)
    window.addEventListener('blur', clear)
    return () => {
      clear()
      document.removeEventListener('pointerover', enter)
      disabled.removeEventListener('change', clear)
      window.removeEventListener('blur', clear)
    }
  }, [resolvedTheme])

  return (
    <svg width="0" height="0" aria-hidden className="absolute pointer-events-none">
      <defs>
        <filter id="glass-rim" x="0%" y="0%" width="100%" height="100%" colorInterpolationFilters="sRGB">
          <feImage ref={map} width="100%" height="100%" preserveAspectRatio="none" result="rim" />
          <feDisplacementMap ref={lens} in="SourceGraphic" in2="rim" xChannelSelector="R" yChannelSelector="G" />
        </filter>
      </defs>
    </svg>
  )
}
