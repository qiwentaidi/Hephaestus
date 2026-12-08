import { useRef, useState, type ClipboardEvent } from 'react'
import { FileArchive, FileText, Link2, Plus, X } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { useI18n } from '@/lib/i18n'
import type { AuditMaterialSource } from '@/lib/api/audit-material'

type MaterialLocation = Exclude<AuditMaterialSource, 'upload'>

export type TaskMaterial =
  | { source: 'upload'; file: File }
  | { source: MaterialLocation; location: string }

/** A target list imported from the operator's txt/csv file. */
export interface TaskTargetList {
  fileName: string
  targets: string[]
}

export const MAX_TARGET_LIST = 500
const MAX_TARGET_FILE_BYTES = 2 << 20

export function isHTTPSMaterialURL(value: string) {
  try {
    const url = new URL(value)
    return /^https:\/\//i.test(value) && url.protocol === 'https:' && Boolean(url.hostname) && !url.username && !url.password
  } catch {
    return false
  }
}

/**
 * Reads one target per line. CSV rows contribute their first cell so an
 * exported asset sheet can be dropped in as-is; blank lines and #comments are
 * ignored and duplicates collapse.
 */
export function parseTargetList(text: string): string[] {
  const seen = new Set<string>()
  for (const line of text.replace(/^\uFEFF/, '').split(/\r?\n/)) {
    const trimmed = line.trim()
    if (!trimmed || trimmed.startsWith('#')) continue
    const target = trimmed.split(/[,;\t]/)[0].trim().replace(/^"|"$/g, '').trim()
    if (target) seen.add(target)
  }
  return [...seen]
}

function materialName(material: TaskMaterial) {
  if (material.source === 'upload') return material.file.name
  if (material.source === 'directory' || !isHTTPSMaterialURL(material.location)) return material.location
  const url = new URL(material.location)
  return `${url.host}${url.pathname}`
}

export function TaskObjectiveComposer({
  id, placeholder, required, materialKind, value, onChange, material, onMaterialChange, targetList, onTargetListChange, disabled,
}: {
  id: string
  placeholder: string
  required: boolean
  materialKind?: 'source' | 'apk'
  value: string
  onChange: (value: string) => void
  material?: TaskMaterial
  onMaterialChange: (material?: TaskMaterial) => void
  /** Passing this enables the target-list upload entry (penetration test). */
  targetList?: TaskTargetList
  onTargetListChange?: (list?: TaskTargetList) => void
  disabled: boolean
}) {
  const { t } = useI18n()
  const copy = t.aiPlan
  const [adding, setAdding] = useState<MaterialLocation>()
  const [location, setLocation] = useState('')
  const [error, setError] = useState('')
  const fileInput = useRef<HTMLInputElement>(null)
  const locationInput = useRef<HTMLInputElement>(null)
  const focusLocation = useRef(false)
  const menuButton = useRef<HTMLButtonElement>(null)
  const textarea = useRef<HTMLTextAreaElement>(null)
  const apk = materialKind === 'apk'
  const targetMode = Boolean(onTargetListChange)
  const extensions = apk ? ['.apk', '.ipa'] : ['.zip']
  const sources: MaterialLocation[] = apk ? ['download'] : ['download', 'repository', 'directory']
  const fileError = apk ? copy.materialAPKHint : copy.materialZIPHint
  const canAttach = Boolean(materialKind) || targetMode

  const attach = (next: TaskMaterial) => {
    onMaterialChange(next)
    setAdding(undefined)
    setError('')
  }

  const addLocation = () => {
    if (!adding || disabled) return
    const next = location.trim()
    if (adding === 'directory' ? !next.startsWith('/') : !isHTTPSMaterialURL(next)) {
      setError(adding === 'directory' ? copy.materialDirectoryRequired : copy.materialHTTPSRequired)
      return
    }
    attach({ source: adding, location: next })
    menuButton.current?.focus()
  }

  const pasteLink = (event: ClipboardEvent<HTMLTextAreaElement>) => {
    if (!apk || disabled) return
    const link = event.clipboardData.getData('text').trim()
    if (!isHTTPSMaterialURL(link)) return
    event.preventDefault()
    attach({ source: 'download', location: link })
  }

  const selectFile = async (file: File) => {
    if (targetMode) {
      if (file.size === 0 || file.size > MAX_TARGET_FILE_BYTES) {
        setError(copy.targetFileHint)
        return
      }
      const targets = parseTargetList(await file.text())
      if (!targets.length) {
        setError(copy.targetFileEmpty)
        return
      }
      if (targets.length > MAX_TARGET_LIST) {
        setError(copy.targetFileLimit)
        return
      }
      onTargetListChange?.({ fileName: file.name, targets })
      setError('')
      return
    }
    if (!extensions.some(ext => file.name.toLowerCase().endsWith(ext)) || file.size === 0 || file.size > 256 * 1024 * 1024) {
      setError(fileError)
      return
    }
    attach({ source: 'upload', file })
  }

  const chipLabel = material ? materialName(material) : ''
  const targetChip = targetList ? `${targetList.fileName} · ${copy.targetFileCount.replace('{count}', String(targetList.targets.length))}` : ''
  return (
    <div className="space-y-2">
      <Label htmlFor={id}>{copy.objective}</Label>
      <div
        data-slot="task-objective-composer"
        className="min-h-36 rounded-md border border-[var(--input-panel-border)] bg-[var(--input-panel-bg)] shadow-sm focus-within:ring-2 focus-within:ring-ring/40"
      >
        <Textarea
          ref={textarea}
          data-slot="task-objective-composer-textarea"
          id={id}
          value={value}
          onChange={(event) => onChange(event.target.value)}
          onPaste={pasteLink}
          disabled={disabled}
          required={required}
          placeholder={placeholder}
          className="h-24 min-h-24 field-sizing-fixed resize-none overflow-y-auto rounded-md border-0 bg-transparent px-3 py-2.5 leading-6 shadow-none focus-visible:ring-0 dark:bg-transparent"
        />
        {adding && (
          <div className="flex flex-wrap gap-2 px-3 pb-2">
            <Input
              ref={locationInput}
              aria-label={copy.materialSources[adding]}
              value={location}
              onChange={(event) => { setLocation(event.target.value); setError('') }}
              placeholder={adding === 'directory' ? '/srv/app/source' : 'https://…'}
              inputMode={adding === 'directory' ? undefined : 'url'}
              aria-invalid={Boolean(error)}
              className="h-8 min-w-32 flex-1"
              disabled={disabled}
              onKeyDown={(event) => {
                if (event.key === 'Enter' && !event.nativeEvent.isComposing) {
                  event.preventDefault()
                  addLocation()
                }
              }}
            />
            <Button type="button" size="sm" onClick={addLocation} disabled={disabled}>{t.common.add}</Button>
            <Button type="button" size="sm" variant="ghost" disabled={disabled} onClick={() => {
              setAdding(undefined)
              setError('')
              menuButton.current?.focus()
            }}>{t.common.cancel}</Button>
          </div>
        )}
        {error && <p role="alert" className="px-3 pb-2 text-xs text-destructive">{error}</p>}
        {canAttach && <div className="flex flex-wrap items-center gap-2 px-2.5 pb-2.5">
          <input
            ref={fileInput}
            type="file"
            accept={targetMode ? '.txt,.csv,text/plain,text/csv' : extensions.join(',')}
            hidden
            disabled={disabled}
            onChange={async (event) => {
              const file = event.target.files?.[0]
              event.target.value = ''
              if (!file) return
              await selectFile(file)
            }}
          />
          <DropdownMenu modal={false}>
            <Tooltip>
              <TooltipTrigger asChild>
                <DropdownMenuTrigger asChild>
                  <Button
                    ref={menuButton}
                    type="button"
                    size="icon"
                    variant="ghost"
                    className="size-9 shrink-0 rounded-md hover:bg-[var(--input-panel-action-bg-hover)]"
                    aria-label={targetMode ? copy.addTargetList : copy.addMaterial}
                    disabled={disabled}
                  >
                    <Plus className="size-4" aria-hidden="true" />
                  </Button>
                </DropdownMenuTrigger>
              </TooltipTrigger>
              <TooltipContent side="top" className="[&_[data-slot=tooltip-arrow]]:hidden">{targetMode ? copy.addTargetList : copy.addMaterial}</TooltipContent>
            </Tooltip>
            <DropdownMenuContent align="start" onCloseAutoFocus={(event) => {
              if (focusLocation.current) {
                focusLocation.current = false
                event.preventDefault()
                locationInput.current?.focus()
              }
            }}>
              {targetMode
                ? <DropdownMenuItem onSelect={() => fileInput.current?.click()}>{copy.materialTargetList}</DropdownMenuItem>
                : <>
                  <DropdownMenuItem onSelect={() => fileInput.current?.click()}>{copy.materialUpload[materialKind!]}</DropdownMenuItem>
                  {sources.map((source) => (
                    <DropdownMenuItem key={source} onSelect={() => {
                      focusLocation.current = true
                      setAdding(source)
                      setLocation(material && material.source === source ? material.location : '')
                      setError('')
                    }}>{copy.materialSources[source]}</DropdownMenuItem>
                  ))}
                </>}
            </DropdownMenuContent>
          </DropdownMenu>
          {targetList && (
            <span className="inline-flex min-w-0 max-w-full items-center gap-1.5 rounded-md border border-[var(--input-panel-action-border)] bg-[var(--input-panel-action-bg)] py-0.5 pl-2 pr-0.5 text-xs text-muted-foreground">
              <FileText className="size-3.5 shrink-0" aria-hidden="true" />
              <span className="truncate" title={targetChip}>{targetChip}</span>
              <Button
                type="button"
                variant="ghost"
                size="icon"
                className="size-6 shrink-0"
                aria-label={copy.removeTargetList}
                disabled={disabled}
                onClick={() => {
                  onTargetListChange?.(undefined)
                  setError('')
                  textarea.current?.focus()
                }}
              >
                <X className="size-3.5" aria-hidden="true" />
              </Button>
            </span>
          )}
          {!targetMode && material && (
            <span className="inline-flex min-w-0 max-w-full items-center gap-1.5 rounded-md border border-[var(--input-panel-action-border)] bg-[var(--input-panel-action-bg)] py-0.5 pl-2 pr-0.5 text-xs text-muted-foreground">
              {material.source === 'upload' ? <FileArchive className="size-3.5 shrink-0" aria-hidden="true" /> : <Link2 className="size-3.5 shrink-0" aria-hidden="true" />}
              <span className="truncate" title={chipLabel}>{chipLabel}</span>
              <Button
                type="button"
                variant="ghost"
                size="icon"
                className="size-6 shrink-0"
                aria-label={copy.removeMaterial}
                disabled={disabled}
                onClick={() => {
                  onMaterialChange(undefined)
                  setError('')
                  textarea.current?.focus()
                }}
              >
                <X className="size-3.5" aria-hidden="true" />
              </Button>
            </span>
          )}
        </div>}
      </div>
    </div>
  )
}
