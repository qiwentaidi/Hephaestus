'use client'

import { useState } from 'react'
import { BrainCircuit, Check, ChevronDown } from 'lucide-react'
import { Command, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from '@/components/ui/command'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import type { AIWorkbenchModelOption } from '@/lib/api/ai-workbench'
import { useI18n } from '@/lib/i18n'
import { cn } from '@/lib/utils'

export function modelValue(option?: AIWorkbenchModelOption | null) {
  return option ? `${option.providerId}::${option.model}` : ''
}

export function WorkbenchModelSelector({ options, value, onChange, disabled, sideChat = false }: {
  options: AIWorkbenchModelOption[]
  value: string
  onChange: (value: string) => void
  disabled: boolean
  sideChat?: boolean
}) {
  const [open, setOpen] = useState(false)
  const { t } = useI18n()
  const l = t.aiWorkbench
  const selected = options.find(option => modelValue(option) === value)
  const label = selected ? [selected.providerName, selected.model].filter(Boolean).join(' · ') : l.selectModel
  const groups = new Map<string, AIWorkbenchModelOption[]>()
  for (const option of options) {
    const group = groups.get(option.providerId)
    if (group) group.push(option)
    else groups.set(option.providerId, [option])
  }

  return <Popover open={open && !disabled} onOpenChange={setOpen}>
    <PopoverTrigger asChild>
      <button type="button" disabled={disabled} aria-label={selected ? `${l.selectModel}: ${label}` : label}
        data-slot={sideChat ? 'ai-workbench-side-chat-model-trigger' : 'ai-workbench-model-trigger'}
        className={cn('flex h-9 min-w-0 items-center gap-1.5 rounded-lg px-2 text-xs hover:bg-[var(--input-panel-action-bg-hover)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:opacity-50',
          sideChat ? 'max-w-[210px]' : 'max-w-[260px]', !selected && 'text-muted-foreground')}>
        <BrainCircuit className="size-4 shrink-0 text-muted-foreground" />
        <span className="hidden truncate md:block">{label}</span>
        {!sideChat && <span className="truncate md:hidden">{selected?.model || label}</span>}
        <ChevronDown className={cn('size-3.5 shrink-0 text-muted-foreground', sideChat && 'hidden md:block')} />
      </button>
    </PopoverTrigger>
    <PopoverContent side="top" align="end" sideOffset={8} collisionPadding={12} className="w-80 max-w-[calc(100vw-24px)] overflow-hidden rounded-xl p-0">
      <Command label={l.selectModel} loop>
        <CommandInput placeholder={l.searchModels} />
        <CommandList className="max-h-[min(300px,calc(var(--radix-popover-content-available-height)-3rem))]">
          <CommandEmpty>{l.noMatchingModels}</CommandEmpty>
          {Array.from(groups, ([id, models]) => (
            <CommandGroup key={id} heading={models[0].providerName || id}>
              {models.map(option => {
                const key = modelValue(option)
                return <CommandItem key={key} value={key} keywords={[option.providerName, option.model]}
                  disabled={!option.configured || !option.enabled}
                  onSelect={() => { setOpen(false); onChange(key) }}>
                  <span className="min-w-0 break-all">{option.model}</span>
                  {key === value && <Check className="ml-auto size-4 shrink-0 text-primary" />}
                </CommandItem>
              })}
            </CommandGroup>
          ))}
        </CommandList>
      </Command>
    </PopoverContent>
  </Popover>
}
