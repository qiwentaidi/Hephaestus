'use client'

import { Suspense } from 'react'
import { SettingsContent } from './components/SettingsContent'

export default function SettingsPage() {
  return (
    <div className="flex h-full min-h-0 min-w-0 overflow-hidden">
      <Suspense fallback={<div className="flex-1" />}>
        <SettingsContent />
      </Suspense>
    </div>
  )
}
