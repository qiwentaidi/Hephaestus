'use client'

import { useCallback, useEffect, useState } from 'react'
import { Info, Laptop, Loader2, RefreshCw, Save, Shield, Sparkles, TriangleAlert } from 'lucide-react'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { PasswordInput } from '@/components/ui/password-input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import {
  getExecutionConfig,
  saveExecutionConfig,
  testExecutionConfig,
  type ExecutionAuthMode,
  type ExecutionConfig,
  type ExecutionConfigPayload,
  type ExecutionMode,
} from '@/lib/api/execution'
import { useI18n } from '@/lib/i18n'
import toast from '@/lib/toast'
import { cn } from '@/lib/utils'

const MODE_ICONS = {
  auto: Sparkles,
  isolated: Shield,
  local: Laptop,
} as const

export function ExecutionEnvironmentTab() {
  const { t } = useI18n()
  const i18n = t.executionEnvironment
  const [config, setConfig] = useState<ExecutionConfig | null>(null)
  const [mode, setMode] = useState<ExecutionMode>('auto')
  const [url, setUrl] = useState('')
  const [auth, setAuth] = useState<ExecutionAuthMode>('token')
  const [token, setToken] = useState('')
  const [loading, setLoading] = useState(true)
  const [saving, setSaving] = useState(false)
  const [testing, setTesting] = useState(false)
  const [loadError, setLoadError] = useState('')

  const applyConfig = useCallback((next: ExecutionConfig) => {
    setConfig(next)
    setMode(next.mode)
    setUrl(next.executorUrl || '')
    setAuth(next.executorAuth === 'socket-session' ? 'socket-session' : 'token')
    setToken('')
  }, [])

  const load = useCallback(async () => {
    setLoading(true)
    setLoadError('')
    try {
      applyConfig(await getExecutionConfig())
    } catch {
      setLoadError(i18n.loadFailed)
    } finally {
      setLoading(false)
    }
  }, [applyConfig, i18n.loadFailed])

  useEffect(() => {
    void load()
  }, [load])

  const payload = (): ExecutionConfigPayload => ({
    mode,
    executorUrl: url.trim(),
    executorAuth: auth,
    executorToken: token.trim(),
  })

  const validateEndpoint = (): string | null => {
    if (mode === 'local' || config?.envOverride) return null
    if (mode === 'isolated' && !url.trim()) return i18n.requiredUrl
    if (url.trim() && auth === 'token' && !config?.tokenConfigured && !token.trim()) {
      return i18n.tokenRequired
    }
    return null
  }

  const handleSave = async () => {
    const validation = validateEndpoint()
    if (validation) {
      toast.error(validation)
      return
    }
    setSaving(true)
    try {
      applyConfig(await saveExecutionConfig(payload()))
      toast.success(i18n.saveSuccess)
    } catch (error) {
      toast.error(`${i18n.saveFailed}: ${error instanceof Error ? error.message : ''}`)
    } finally {
      setSaving(false)
    }
  }

  const handleTest = async () => {
    const validation = validateEndpoint()
    if (validation) {
      toast.error(validation)
      return
    }
    if (!url.trim()) {
      toast.error(i18n.requiredUrl)
      return
    }
    setTesting(true)
    try {
      await testExecutionConfig(payload())
      toast.success(i18n.testSuccess)
    } catch (error) {
      toast.error(`${i18n.testFailed}: ${error instanceof Error ? error.message : ''}`)
    } finally {
      setTesting(false)
    }
  }

  if (loading) {
    return (
      <div className="flex items-center gap-2 text-sm text-muted-foreground">
        <Loader2 className="size-4 animate-spin" />
        {i18n.loading}
      </div>
    )
  }

  if (!config) {
    return (
      <div className="space-y-3">
        <Alert variant="destructive">
          <TriangleAlert />
          <AlertDescription>{loadError || i18n.loadFailed}</AlertDescription>
        </Alert>
        <Button variant="outline" size="sm" onClick={() => void load()}>
          <RefreshCw className="size-4" />
          {i18n.retry}
        </Button>
      </div>
    )
  }

  const modeLocked = config.modeSource === 'env'
  const isLocal = config.effectiveMode === 'local'
  const isolatedMissing = config.effectiveMode === 'isolated' && !config.executorUrl
  const warningLocal = mode === 'local' || (isLocal && mode === 'auto')
  const warningIsolatedMissing = (mode === 'isolated' && !url.trim()) || (isolatedMissing && mode !== 'local')
  const effectiveLabel = isLocal
    ? i18n.effective.local
    : config.executorUrl
      ? i18n.effective.isolated
      : i18n.effective.isolatedUnconfigured
  const testDisabled = mode === 'local' || !url.trim() || saving || testing
  const modes: Array<{ value: ExecutionMode; title: string; description?: string }> = [
    { value: 'auto', title: i18n.modes.auto.title, description: i18n.modes.auto.description },
    { value: 'isolated', title: i18n.modes.isolated.title, description: i18n.modes.isolated.description },
    { value: 'local', title: i18n.modes.local.title, description: i18n.modes.local.description },
  ]

  return (
    <div className="space-y-7">
      <section className="space-y-4 border-b border-border/70 pb-7">
        <div className="space-y-1">
          <h2 className="text-lg font-semibold">{i18n.title}</h2>
          <p className="text-sm leading-relaxed text-muted-foreground">{i18n.description}</p>
        </div>

        <div className="space-y-2">
          <Label>{i18n.modeLabel}</Label>
          <div role="radiogroup" aria-label={i18n.modeLabel} className="grid gap-3 md:grid-cols-3">
            {modes.map((option) => {
              const selected = mode === option.value
              const Icon = MODE_ICONS[option.value]
              return (
                <button
                  key={option.value}
                  type="button"
                  role="radio"
                  aria-checked={selected}
                  disabled={modeLocked || saving}
                  onClick={() => setMode(option.value)}
                  className={cn(
                    'flex min-h-28 flex-col items-start gap-2 rounded-lg border p-3 text-left transition-colors outline-none',
                    'focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/50',
                    selected
                      ? 'border-primary bg-primary/5'
                      : 'border-border/70 bg-card hover:border-primary/40',
                    (modeLocked || saving) && 'cursor-not-allowed opacity-70',
                  )}
                >
                  <span className="flex items-center gap-2 text-sm font-medium">
                    <Icon className="size-4" />
                    {option.title}
                  </span>
                  {option.description && (
                    <span className="text-xs leading-relaxed text-muted-foreground">{option.description}</span>
                  )}
                </button>
              )
            })}
          </div>
        </div>

        {modeLocked && (
          <p className="flex items-start gap-2 text-xs leading-relaxed text-muted-foreground">
            <Info className="mt-0.5 size-3.5 shrink-0" />
            {i18n.modeEnvOverride}
          </p>
        )}

        <div className="flex flex-wrap items-center gap-2">
          <span className="text-xs text-muted-foreground">{i18n.current}</span>
          <Badge
            variant="outline"
            className={cn(
              isLocal || (config.effectiveMode === 'isolated' && !config.executorUrl)
                ? 'border-amber-500/30 bg-amber-500/10 text-amber-700 dark:text-amber-300'
                : 'border-primary/30 bg-primary/10 text-primary',
            )}
          >
            {effectiveLabel}
          </Badge>
        </div>

        {warningLocal && (
          <Alert className="border-amber-500/30 bg-amber-500/10 text-amber-700 dark:text-amber-300 [&>svg]:text-current">
            <TriangleAlert />
            <AlertTitle>{i18n.localWarningTitle}</AlertTitle>
            <AlertDescription className="text-amber-700/90 dark:text-amber-300/90">
              {i18n.localWarning}
            </AlertDescription>
          </Alert>
        )}

        {warningIsolatedMissing && (
          <Alert className="border-amber-500/30 bg-amber-500/10 text-amber-700 dark:text-amber-300 [&>svg]:text-current">
            <TriangleAlert />
            <AlertDescription className="text-amber-700/90 dark:text-amber-300/90">
              {i18n.isolatedUnconfiguredWarning}
            </AlertDescription>
          </Alert>
        )}
      </section>

      {mode !== 'local' && (
        <section className="space-y-4 border-b border-border/70 pb-7">
          <div className="space-y-1">
            <h3 className="text-sm font-medium">{i18n.connectionTitle}</h3>
            <p className="text-xs leading-relaxed text-muted-foreground">{i18n.connectionDescription}</p>
          </div>
          {config.envOverride && (
            <p className="flex items-start gap-2 text-xs leading-relaxed text-muted-foreground">
              <Info className="mt-0.5 size-3.5 shrink-0" />
              {i18n.endpointEnvOverride}
            </p>
          )}
          <div className="grid gap-4 md:grid-cols-2">
            <div className="grid gap-1.5 md:col-span-2">
              <Label htmlFor="execution-url">{i18n.urlLabel}</Label>
              <Input
                id="execution-url"
                value={url}
                onChange={(event) => setUrl(event.target.value)}
                placeholder={i18n.urlPlaceholder}
                disabled={config.envOverride || saving}
                autoComplete="off"
                spellCheck={false}
              />
            </div>
            <div className="grid gap-1.5">
              <Label htmlFor="execution-auth">{i18n.authLabel}</Label>
              <Select
                value={auth}
                onValueChange={(value) => setAuth(value as ExecutionAuthMode)}
                disabled={config.envOverride || saving}
              >
                <SelectTrigger id="execution-auth" className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="token">{i18n.authToken}</SelectItem>
                  <SelectItem value="socket-session">{i18n.authSocketSession}</SelectItem>
                </SelectContent>
              </Select>
            </div>
            {auth === 'token' && (
              <div className="grid gap-1.5">
                <Label htmlFor="execution-token">{i18n.tokenLabel}</Label>
                <PasswordInput
                  id="execution-token"
                  value={token}
                  onChange={(event) => setToken(event.target.value)}
                  placeholder={config.tokenConfigured ? i18n.tokenConfiguredPlaceholder : i18n.tokenPlaceholder}
                  disabled={config.envOverride || saving}
                  autoComplete="off"
                />
              </div>
            )}
          </div>
        </section>
      )}

      <div className="flex flex-wrap items-center justify-end gap-2">
        <Button
          variant="outline"
          disabled={testDisabled}
          onClick={() => void handleTest()}
        >
          {testing ? <Loader2 className="size-4 animate-spin" /> : <RefreshCw className="size-4" />}
          {testing ? i18n.testing : i18n.testConnection}
        </Button>
        <Button disabled={saving} onClick={() => void handleSave()}>
          {saving ? <Loader2 className="size-4 animate-spin" /> : <Save className="size-4" />}
          {saving ? i18n.saving : i18n.save}
        </Button>
      </div>
    </div>
  )
}
