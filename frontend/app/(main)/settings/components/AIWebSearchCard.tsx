'use client'

import { useEffect, useState } from 'react'
import { Check, ChevronRight, Loader2, Network, Play, Search } from 'lucide-react'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { PasswordInput } from '@/components/ui/password-input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import {
  getAIWebSearchSettings,
  saveAIWebSearchSettings,
  testAIWebSearch,
  type AIWebSearchBackend,
  type AIWebSearchSettings,
} from '@/lib/api/ai-web-search'
import { useI18n } from '@/lib/i18n'
import toast from '@/lib/toast'

const sources = [
  'deepseek-search',
  'cleversee',
  'searxng',
  'ddgs',
  'brave-free',
  'tavily',
  'deepseek',
  'qwen-search',
] as const
const keys = {
  'deepseek-search': ['deepSeekApiKey', 'deepSeekKeySet'],
  cleversee: ['cleverSeeApiKey', 'cleverSeeKeySet'],
  'brave-free': ['braveApiKey', 'braveKeySet'],
  tavily: ['tavilyApiKey', 'tavilyKeySet'],
} as const

type Draft = AIWebSearchSettings & Partial<Record<(typeof keys)[keyof typeof keys][0], string>>
function credential(source: AIWebSearchBackend, s: Draft) {
  if (source === 'deepseek-search' && !s.independent) return
  if (source in keys) return keys[source as keyof typeof keys]
}

export function AIWebSearchCard() {
  const {
    t: { aiConfig: t },
  } = useI18n()
  const [saved, setSaved] = useState<Draft>()
  const [draft, setDraft] = useState<Draft>()
  const [saving, setSaving] = useState(false)
  const [testing, setTesting] = useState<AIWebSearchBackend>()
  const [failed, setFailed] = useState(false)
  const [loadFailed, setLoadFailed] = useState(false)
  const [editing, setEditing] = useState(false)

  useEffect(() => {
    let cancelled = false
    getAIWebSearchSettings()
      .then((data) => {
        if (!cancelled) {
          setSaved(data)
          setDraft(data)
        }
      })
      .catch((error) => {
        if (!cancelled) {
          setLoadFailed(true)
          toast.error(t.webSearchLoadFailed + ' ' + String(error))
        }
      })
    return () => {
      cancelled = true
    }
  }, [t.webSearchLoadFailed])

  const rekey = !!saved?.deepSeekKeySet && draft?.deepSeekBaseUrl !== saved.deepSeekBaseUrl
  function ready(source: AIWebSearchBackend, data: Draft) {
    if (source === 'searxng') return !!data.searxngBaseUrl.trim()
    const pair = credential(source, data)
    return !pair || data[pair[1]] || !!data[pair[0]]?.trim()
  }
  const dirty = saved !== draft
  const incomplete =
    draft &&
    ((rekey && !draft.deepSeekApiKey?.trim()) ||
      (draft.enabled &&
        (!ready(draft.backend, draft) || (draft.fallbackEnabled && !ready(draft.fallback, draft)))))

  useEffect(() => {
    if (!draft || !dirty || saving || failed || incomplete || editing) return
    const timer = setTimeout(() => {
      setSaving(true)
      saveAIWebSearchSettings(draft)
        .then((data) => {
          setSaved(data)
          setDraft((current) => {
            if (!current || current === draft) return data
            const next = { ...current }
            for (const [field, flag] of Object.values(keys)) {
              next[flag] = data[flag]
              if (next[field] === draft[field]) delete next[field]
            }
            return next
          })
        })
        .catch((error) => {
          setFailed(true)
          toast.error(t.webSearchSaveFailed + ' ' + String(error))
        })
        .finally(() => setSaving(false))
    }, 120)
    return () => clearTimeout(timer)
  }, [draft, dirty, saving, failed, incomplete, editing, t.webSearchSaveFailed])

  if (!draft)
    return (
      <div className="p-4 text-sm">
        {loadFailed ? t.webSearchLoadFailed : <Loader2 className="size-4 animate-spin" />}
      </div>
    )
  const s = draft
  const labels = {
    'deepseek-search': 'DeepSeek Search',
    cleversee: t.webSearchAli,
    searxng: 'SearXNG',
    ddgs: 'DuckDuckGo',
    'brave-free': 'Brave',
    tavily: 'Tavily',
    deepseek: t.webSearchLegacy,
    'qwen-search': t.webSearchQwen,
  }
  function change(patch: Partial<Draft>) {
    setFailed(false)
    setDraft((current) => {
      if (!current) return current
      const next = { ...current, ...patch }
      if (
        next.backend !== 'deepseek-search' &&
        (!next.fallbackEnabled || next.fallback !== 'deepseek-search') &&
        rekey
      ) {
        next.deepSeekBaseUrl = saved!.deepSeekBaseUrl
        next.deepSeekApiKey = undefined
      }
      return next
    })
  }
  async function test(backend: AIWebSearchBackend) {
    setTesting(backend)
    try {
      const results = await testAIWebSearch({ ...s, backend })
      toast.success(t.webSearchTestSuccess.replace('{count}', String(results.length)))
    } catch (error) {
      toast.error(t.webSearchTestFailed + ' ' + String(error))
    } finally {
      setTesting(undefined)
    }
  }
  const edit = {
    onFocus: () => setEditing(true),
    onBlur: () => setEditing(false),
    onKeyDown: (event: React.KeyboardEvent<HTMLInputElement>) => {
      if (event.key === 'Enter' && !event.nativeEvent.isComposing) event.currentTarget.blur()
    },
  }
  function fields(backup: boolean) {
    const source = backup ? s.fallback : s.backend
    const title = backup ? t.webSearchFallback : t.webSearchPrimary
    const pair = credential(source, s)
    const probe = (
      <Button
        type="button"
        variant="outline"
        size="sm"
        className="shrink-0 gap-1.5"
        disabled={
          !!testing || !ready(source, s) || (source === 'deepseek-search' && rekey && !s.deepSeekApiKey)
        }
        aria-label={title + ' · ' + t.webSearchTest}
        onClick={() => test(source)}
      >
        {testing === source ? <Loader2 className="size-3.5 animate-spin" /> : <Play className="size-3.5" />}
        {t.webSearchTest}
      </Button>
    )
    return (
      <section className="grid min-w-0 gap-3">
        <div className="flex items-center justify-between gap-2">
          <h4 className="text-sm font-semibold">{title}</h4>
          {backup ? (
            <Switch
              checked={s.fallbackEnabled}
              aria-label={title}
              onCheckedChange={(fallbackEnabled) =>
                change({
                  fallbackEnabled,
                  fallback:
                    s.fallback && s.fallback !== s.backend
                      ? s.fallback
                      : s.backend === 'cleversee'
                        ? 'deepseek-search'
                        : 'cleversee',
                })
              }
            />
          ) : (
            probe
          )}
        </div>
        {backup && s.fallbackEnabled && (
          <p className="-mt-2 text-xs text-muted-foreground">{t.webSearchFallbackHint}</p>
        )}
        {(!backup || s.fallbackEnabled) && (
          <>
            <div className="flex flex-wrap items-center gap-2">
              <Select
                value={source}
                onValueChange={(v: AIWebSearchBackend) =>
                  change(
                    backup
                      ? { fallback: v }
                      : { backend: v, fallback: v === s.fallback ? s.backend : s.fallback },
                  )
                }
              >
                <SelectTrigger aria-label={title} className="h-9 min-w-0 flex-[2_1_10rem]">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {sources
                    .filter((v) => !backup || v !== s.backend)
                    .map((v) => (
                      <SelectItem key={v} value={v}>
                        {labels[v]}
                      </SelectItem>
                    ))}
                </SelectContent>
              </Select>
              {source === 'cleversee' && (
                <Select
                  value={s.cleverSeeEngine}
                  onValueChange={(cleverSeeEngine) => change({ cleverSeeEngine })}
                >
                  <SelectTrigger aria-label={t.webSearchEdition} className="h-9 flex-[1_1_8rem]">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="CNLiteBasic">{t.webSearchLite}</SelectItem>
                    <SelectItem value="CNAuto">{t.webSearchAuto}</SelectItem>
                    <SelectItem value="GlobalAdvanced">{t.webSearchGlobal}</SelectItem>
                  </SelectContent>
                </Select>
              )}
              {backup && !pair && probe}
            </div>
            {source === 'deepseek-search' && (
              <div className="flex flex-wrap gap-4 text-xs">
                {[true, false].map((value) => (
                  <label key={String(value)} className="flex cursor-pointer items-center gap-2">
                    <input
                      type="radio"
                      name="search-credential"
                      className="accent-primary"
                      checked={s.independent === value}
                      onChange={() =>
                        change({
                          independent: value,
                          ...(!value && rekey
                            ? { deepSeekBaseUrl: saved?.deepSeekBaseUrl, deepSeekApiKey: undefined }
                            : {}),
                        })
                      }
                    />
                    {value ? t.webSearchIndependent : t.webSearchReuse}
                  </label>
                ))}
              </div>
            )}
            {(source === 'searxng' || (source === 'deepseek-search' && s.independent)) && (
              <div className="grid gap-1.5">
                <Label htmlFor={source + '-url'} className="text-xs">
                  Base URL
                </Label>
                {source === 'searxng' ? (
                  <Input
                    {...edit}
                    id={source + '-url'}
                    value={s.searxngBaseUrl}
                    placeholder="https://search.example.com"
                    onChange={(e) => change({ searxngBaseUrl: e.target.value })}
                  />
                ) : (
                  <Input
                    {...edit}
                    id={source + '-url'}
                    value={s.deepSeekBaseUrl}
                    placeholder="https://api.deepseek.com"
                    onChange={(e) => change({ deepSeekBaseUrl: e.target.value, deepSeekApiKey: undefined })}
                  />
                )}
                {source === 'searxng' && (
                  <span className="text-xs text-muted-foreground">{t.webSearchJSON}</span>
                )}
              </div>
            )}
            {pair && (
              <div className="grid gap-1.5">
                <Label htmlFor={source + '-key'} className="text-xs">
                  API Key
                </Label>
                <div className="flex flex-wrap items-center gap-2">
                  <PasswordInput
                    {...edit}
                    key={source}
                    id={source + '-key'}
                    className="min-w-0 flex-[1_1_13rem]"
                    autoComplete="new-password"
                    value={s[pair[0]] ?? ''}
                    placeholder={
                      source === 'deepseek-search' && rekey
                        ? t.webSearchRekey
                        : s[pair[1]]
                          ? t.webSearchMask
                          : t.webSearchKeyRequired
                    }
                    onChange={(e) => change({ [pair[0]]: e.target.value || undefined })}
                  />
                  {backup && probe}
                </div>
              </div>
            )}
            {(source === 'deepseek' || source === 'qwen-search') && (
              <p className="text-xs text-muted-foreground">{t.webSearchReuse}</p>
            )}
          </>
        )}
      </section>
    )
  }
  return (
    <div className="grid min-w-0 gap-4 rounded-md border bg-card p-4 shadow-sm">
      <div className="flex items-center gap-2 border-b pb-3">
        <Search className="size-4 text-primary" />
        <h3 className="flex-1 text-sm font-semibold">{t.webSearchTitle}</h3>
        <span className="flex items-center gap-1 text-xs text-muted-foreground" aria-live="polite">
          {!dirty && <Check className="size-3.5" />}
          {saving ? t.webSearchSaving : dirty ? t.webSearchPending : t.webSearchDone}
        </span>
        {failed && (
          <Button variant="outline" size="sm" onClick={() => setFailed(false)}>
            {t.webSearchSave}
          </Button>
        )}
        <Switch
          aria-label={t.webSearchTitle}
          checked={s.enabled}
          onCheckedChange={(enabled) => change({ enabled })}
        />
      </div>
      {fields(false)}
      <div className="border-t pt-4">{fields(true)}</div>
      <details className="group min-w-0 border-t pt-4">
        <summary className="flex cursor-pointer list-none items-center gap-2 text-sm font-medium">
          <Network className="size-4 text-muted-foreground" />
          {t.webSearchEgress}
          <span className="ml-auto truncate text-xs text-muted-foreground">
            {s.proxy ? s.proxy.replace(/^.*@/, '') : t.webSearchDirect}
          </span>
          <ChevronRight className="size-4 shrink-0 group-open:rotate-90" />
        </summary>
        <Input
          {...edit}
          aria-label={t.webSearchEgress}
          className="mt-3"
          value={s.proxy}
          placeholder={t.webSearchProxyPlaceholder}
          onChange={(e) => change({ proxy: e.target.value })}
        />
      </details>
    </div>
  )
}
