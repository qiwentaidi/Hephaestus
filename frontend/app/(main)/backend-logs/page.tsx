'use client'

import { useEffect } from 'react'
import { useRouter } from 'next/navigation'

export default function BackendLogsPage() {
  const router = useRouter()
  useEffect(() => {
    router.replace('/settings?tabs=logs')
  }, [router])
  return null
}
