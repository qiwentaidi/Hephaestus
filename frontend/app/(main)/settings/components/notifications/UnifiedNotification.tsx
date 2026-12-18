'use client'

import { useEffect, useId, useState } from 'react'
import Image from 'next/image'
import { Check, ChevronRight, Link2, Loader2, Mail } from 'lucide-react'
import { fetchWithAuth } from '@/lib/api'
import toast from 'react-hot-toast'
import { useI18n } from '@/lib/i18n'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { PasswordInput } from '@/components/ui/password-input'
import { Switch } from '@/components/ui/switch'
import { Sheet, SheetContent, SheetHeader, SheetTitle } from '@/components/ui/sheet'

type NotificationEvent = 'vulnerability_found' | 'scan_complete'
type NotificationType = 'dingtalk' | 'wechat' | 'feishu' | 'webhook' | 'jira' | 'email'

type NotificationChannel = {
  id: string
  type: NotificationType
  name: string
  enabled: boolean
  events: NotificationEvent[]
  webhookUrl: string
  secret: string
  baseUrl: string
  projectKey: string
  username: string
  token: string
  issueType: string
  smtpHost: string
  smtpPort: number
  smtpUsername: string
  smtpPassword: string
  from: string
  recipients: string
}

const eventDefaults: NotificationEvent[] = ['vulnerability_found', 'scan_complete']

const channelDefaults: NotificationChannel[] = [
  { id: 'dingtalk', type: 'dingtalk', name: 'DingTalk', enabled: false, events: eventDefaults, webhookUrl: '', secret: '', baseUrl: '', projectKey: '', username: '', token: '', issueType: '', smtpHost: '', smtpPort: 587, smtpUsername: '', smtpPassword: '', from: '', recipients: '' },
  { id: 'wechat', type: 'wechat', name: 'WeCom', enabled: false, events: eventDefaults, webhookUrl: '', secret: '', baseUrl: '', projectKey: '', username: '', token: '', issueType: '', smtpHost: '', smtpPort: 587, smtpUsername: '', smtpPassword: '', from: '', recipients: '' },
  { id: 'feishu', type: 'feishu', name: 'Feishu', enabled: false, events: eventDefaults, webhookUrl: '', secret: '', baseUrl: '', projectKey: '', username: '', token: '', issueType: '', smtpHost: '', smtpPort: 587, smtpUsername: '', smtpPassword: '', from: '', recipients: '' },
  { id: 'webhook', type: 'webhook', name: 'Webhook', enabled: false, events: eventDefaults, webhookUrl: '', secret: '', baseUrl: '', projectKey: '', username: '', token: '', issueType: '', smtpHost: '', smtpPort: 587, smtpUsername: '', smtpPassword: '', from: '', recipients: '' },
  { id: 'jira', type: 'jira', name: 'Jira', enabled: false, events: eventDefaults, webhookUrl: '', secret: '', baseUrl: '', projectKey: '', username: '', token: '', issueType: 'Task', smtpHost: '', smtpPort: 587, smtpUsername: '', smtpPassword: '', from: '', recipients: '' },
  { id: 'email', type: 'email', name: 'Email', enabled: false, events: eventDefaults, webhookUrl: '', secret: '', baseUrl: '', projectKey: '', username: '', token: '', issueType: '', smtpHost: '', smtpPort: 587, smtpUsername: '', smtpPassword: '', from: '', recipients: '' },
]

const eventLabels = {
  zh: { vulnerability_found: '发现漏洞', scan_complete: '扫描完成' },
  en: { vulnerability_found: 'Vulnerability found', scan_complete: 'Scan completed' },
}

const typeLabels = {
  zh: { dingtalk: '钉钉', wechat: '企业微信', feishu: '飞书', webhook: 'Webhook', jira: 'Jira', email: '邮件' },
  en: { dingtalk: 'DingTalk', wechat: 'WeCom', feishu: 'Feishu', webhook: 'Webhook', jira: 'Jira', email: 'Email' },
}

const typeIconAssets: Partial<Record<NotificationType, string>> = {
  dingtalk: '/icon/dingding.svg',
  wechat: '/icon/wechat.svg',
  feishu: '/icon/feishu.svg',
  jira: '/icon/jira.svg',
}

const typeIconComponents: Partial<Record<NotificationType, typeof Link2>> = { webhook: Link2, email: Mail }

function ChannelIcon({ type, className = 'h-4 w-4' }: { type: NotificationType; className?: string }) {
  const asset = typeIconAssets[type]
  if (asset) return <Image src={asset} alt="" aria-hidden="true" width={16} height={16} unoptimized className={className} />
  const Icon = typeIconComponents[type] || Link2
  return <Icon aria-hidden="true" className={className} />
}

const endpoint = '/api/v1/config/notifications'

async function readConfig() {
  const response = await fetchWithAuth(endpoint)
  const result = await response.json()
  if (!response.ok || !result.success || !result.data) throw new Error(result.error)
  const { version, channels } = result.data
  if (channels != null && !Array.isArray(channels)) throw new Error('Invalid channels')
  return { version: version || 1, channels: (channels ?? []) as NotificationChannel[] }
}

function normalizeChannels(incoming: NotificationChannel[]) {
  return channelDefaults.map((fallback) => {
    const found = incoming.find((item) => item.type === fallback.type || item.id === fallback.id)
    return {
      ...fallback,
      ...found,
      events: found ? found.events ?? [] : fallback.events,
      smtpPort: Number(found?.smtpPort || fallback.smtpPort),
    }
  })
}

function configured(channel: NotificationChannel) {
  switch (channel.type) {
    case 'jira':
      return [channel.baseUrl, channel.projectKey, channel.username, channel.token].every(value => value.trim())
    case 'email':
      return Boolean(channel.smtpHost.trim() && channel.from.trim() && channel.recipients.split(/[,;]/).some(value => value.trim()))
        && Number.isInteger(channel.smtpPort) && channel.smtpPort > 0 && channel.smtpPort <= 65535
    default:
      return Boolean(channel.webhookUrl.trim())
  }
}

export function UnifiedNotification() {
  const { language } = useI18n()
  const zh = language === 'zh'
  const copy = zh ? {
    title: '通知渠道',
    enabled: '启用渠道',
    events: '订阅事件',
    save: '保存',
    test: '发送测试',
    saved: '通知配置已保存',
    tested: '测试通知已发送',
    loadFailed: '加载通知配置失败',
    saveFailed: '保存通知配置失败',
    testFailed: '发送测试通知失败',
    config: '连接配置',
    webhook: 'Webhook 地址',
    secret: '签名密钥（可选）',
    jiraUrl: 'Jira 地址',
    projectKey: '项目 Key',
    username: '用户名',
    token: 'API Token',
    issueType: 'Issue 类型',
    smtpHost: 'SMTP 主机',
    smtpPort: 'SMTP 端口',
    smtpUsername: 'SMTP 用户名',
    smtpPassword: 'SMTP 密码',
    from: '发件人',
    recipients: '收件人（逗号或分号分隔）',
    loading: '正在加载…',
    invalid: '请完善当前渠道的必要配置。',
    count: '已启用',
    empty: '未配置',
    noEvents: '未订阅事件',
    cancel: '取消',
    retry: '重试',
  } : {
    title: 'Notification channels',
    enabled: 'Enable channel',
    events: 'Subscribed events',
    save: 'Save',
    test: 'Send test',
    saved: 'Notification configuration saved',
    tested: 'Test notification sent',
    loadFailed: 'Failed to load notification configuration',
    saveFailed: 'Failed to save notification configuration',
    testFailed: 'Failed to send test notification',
    config: 'Connection settings',
    webhook: 'Webhook URL',
    secret: 'Signing secret (optional)',
    jiraUrl: 'Jira URL',
    projectKey: 'Project key',
    username: 'Username',
    token: 'API token',
    issueType: 'Issue type',
    smtpHost: 'SMTP host',
    smtpPort: 'SMTP port',
    smtpUsername: 'SMTP username',
    smtpPassword: 'SMTP password',
    from: 'From',
    recipients: 'Recipients (comma or semicolon separated)',
    loading: 'Loading…',
    invalid: 'Complete the required fields for this channel.',
    count: 'Enabled',
    empty: 'Not configured',
    noEvents: 'No subscriptions',
    cancel: 'Cancel',
    retry: 'Retry',
  }
  const names = zh ? typeLabels.zh : typeLabels.en
  const events = zh ? eventLabels.zh : eventLabels.en
  const [channels, setChannels] = useState<NotificationChannel[]>([])
  const [current, setCurrent] = useState<NotificationChannel | null>(null)
  const [loadFailed, setLoadFailed] = useState(false)
  const [attempt, setAttempt] = useState(0)
  const [saving, setSaving] = useState<NotificationType | null>(null)
  const [testing, setTesting] = useState(false)
  const busy = saving !== null || testing

  useEffect(() => {
    let cancelled = false
    void readConfig().then(({ channels }) => {
      if (!cancelled) setChannels(normalizeChannels(channels))
    }).catch(() => {
      if (!cancelled) setLoadFailed(true)
    })
    return () => { cancelled = true }
  }, [attempt])

  const updateCurrent = (updates: Partial<NotificationChannel>) =>
    setCurrent(previous => previous && { ...previous, ...updates })

  async function save(channel: NotificationChannel) {
    if (busy) return
    if (channel.enabled && !configured(channel)) return toast.error(copy.invalid)
    setSaving(channel.type)
    try {
      // The API replaces the whole list. Preserve other channels, including unknown providers.
      const config = await readConfig()
      const index = config.channels.findIndex(item => item.id === channel.id && item.type === channel.type)
      if (index < 0) config.channels.push(channel)
      else config.channels[index] = channel
      const response = await fetchWithAuth(endpoint, {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(config),
      })
      const result = await response.json()
      if (!response.ok || !result.success) throw new Error(result.error)
      setChannels(normalizeChannels(config.channels))
      setCurrent(null)
      toast.success(copy.saved)
    } catch {
      toast.error(copy.saveFailed)
    } finally {
      setSaving(null)
    }
  }

  async function test() {
    if (!current || busy) return
    if (!configured(current)) return toast.error(copy.invalid)
    setTesting(true)
    try {
      const response = await fetchWithAuth(endpoint + '/test', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ channel: current }),
      })
      const result = await response.json()
      if (!response.ok || !result.success) throw new Error(result.error)
      toast.success(copy.tested)
    } catch {
      toast.error(copy.testFailed)
    } finally {
      setTesting(false)
    }
  }

  if (loadFailed) return (
    <div role="alert" className="flex items-center gap-3 text-sm">
      {copy.loadFailed}
      <Button variant="outline" onClick={() => { setLoadFailed(false); setAttempt(attempt + 1) }}>{copy.retry}</Button>
    </div>
  )
  if (!channels.length) return <div role="status" className="text-sm text-muted-foreground">{copy.loading}</div>

  return (
    <section>
      <div className="mb-3 flex items-center justify-between gap-3">
        <h3 className="text-base font-semibold">{copy.title}</h3>
        <span className="text-sm tabular-nums text-muted-foreground">
          {copy.count} {channels.filter(channel => channel.enabled).length} / {channels.length}
        </span>
      </div>
      <ul className="divide-y divide-border/70 border-y border-border/70">
        {channels.map(channel => {
          const name = names[channel.type]
          const summary = channel.events.map(event => events[event]).filter(Boolean).join(zh ? '、' : ', ')
          return (
            <li key={channel.type} className="relative flex min-h-[72px] items-center gap-4 px-2 transition-colors hover:bg-muted/40">
              <button type="button" disabled={busy} onClick={() => setCurrent(channel)}
                className="flex min-w-0 flex-1 items-center gap-3 py-3 text-left outline-none after:absolute after:inset-0 after:rounded-md focus-visible:after:ring-2 focus-visible:after:ring-ring">
                <ChannelIcon type={channel.type} className="size-6 shrink-0" />
                <span className="min-w-0">
                  <span className="block text-sm font-medium">{name}</span>
                  <span className="mt-1 block text-xs text-muted-foreground">
                    {configured(channel) ? summary || copy.noEvents : copy.empty}
                  </span>
                </span>
              </button>
              {saving === channel.type && <Loader2 className="size-4 animate-spin" />}
              <Switch className="relative z-10" aria-label={copy.enabled + ' ' + name} disabled={busy}
                checked={channel.enabled} onCheckedChange={enabled => {
                  const next = { ...channel, enabled }
                  if (enabled && !configured(channel)) setCurrent(next)
                  else void save(next)
                }} />
              <ChevronRight aria-hidden className="pointer-events-none size-4 text-muted-foreground" />
            </li>
          )
        })}
      </ul>
      <Sheet open={current !== null} onOpenChange={open => { if (!open && !busy) setCurrent(null) }}>
        {current && (
          <SheetContent aria-describedby={undefined} className="w-full gap-0 sm:max-w-[480px]">
            <SheetHeader className="border-b px-6 py-5">
              <SheetTitle className="flex items-center gap-3">
                <ChannelIcon type={current.type} className="size-6" />{names[current.type]}
              </SheetTitle>
            </SheetHeader>
            <fieldset disabled={busy} className="min-h-0 min-w-0 flex-1 space-y-6 overflow-y-auto overscroll-contain px-6 py-5">
              <EventToggle label={copy.enabled} checked={current.enabled} onCheckedChange={enabled => updateCurrent({ enabled })} />
              <div className="space-y-4 border-t pt-5">
                <h3 className="font-semibold">{copy.config}</h3>
                {current.type === 'jira' && <p className="text-sm text-muted-foreground">
                  {zh ? '该渠道会为事件创建 Jira Issue。' : 'This channel creates a Jira issue for each event.'}
                </p>}
                {current.type === 'dingtalk' || current.type === 'wechat' || current.type === 'feishu' || current.type === 'webhook' ? <>
                  <Field label={copy.webhook} secret value={current.webhookUrl} onChange={(value) => updateCurrent({ webhookUrl: value })} placeholder="https://…" />
                  <Field label={copy.secret} value={current.secret} secret onChange={(value) => updateCurrent({ secret: value })} />
                </> : null}
                {current.type === 'jira' ? <>
                  <Field label={copy.jiraUrl} value={current.baseUrl} onChange={(value) => updateCurrent({ baseUrl: value })} placeholder="https://jira.example.com" />
                  <Field label={copy.projectKey} value={current.projectKey} onChange={(value) => updateCurrent({ projectKey: value })} />
                  <Field label={copy.username} value={current.username} onChange={(value) => updateCurrent({ username: value })} />
                  <Field label={copy.token} value={current.token} secret onChange={(value) => updateCurrent({ token: value })} />
                  <Field label={copy.issueType} value={current.issueType} onChange={(value) => updateCurrent({ issueType: value })} />
                </> : null}
                {current.type === 'email' ? <>
                  <Field label={copy.smtpHost} value={current.smtpHost} onChange={(value) => updateCurrent({ smtpHost: value })} placeholder="smtp.example.com" />
                  <Field label={copy.smtpPort} value={String(current.smtpPort || '')} onChange={(value) => updateCurrent({ smtpPort: Number(value) || 0 })} type="number" />
                  <Field label={copy.smtpUsername} value={current.smtpUsername} onChange={(value) => updateCurrent({ smtpUsername: value })} />
                  <Field label={copy.smtpPassword} value={current.smtpPassword} secret onChange={(value) => updateCurrent({ smtpPassword: value })} />
                  <Field label={copy.from} value={current.from} onChange={(value) => updateCurrent({ from: value })} type="email" />
                  <Field label={copy.recipients} value={current.recipients} onChange={(value) => updateCurrent({ recipients: value })} />
                </> : null}
              </div>
              <div className="border-t pt-5">
                <h3 className="mb-2 font-semibold">{copy.events}</h3>
                {eventDefaults.map(event => (
                  <EventToggle key={event} label={events[event]} checked={current.events.includes(event)}
                    onCheckedChange={checked => updateCurrent({
                      events: checked ? [...current.events, event] : current.events.filter(item => item !== event),
                    })} />
                ))}
              </div>
            </fieldset>
            <div className="flex shrink-0 flex-wrap items-center gap-2 border-t p-4 pb-[max(16px,env(safe-area-inset-bottom))] sm:px-6">
              <Button variant="outline" className="mr-auto" onClick={test} disabled={busy}>
                {testing && <Loader2 className="size-4 animate-spin" />}{copy.test}
              </Button>
              <Button variant="ghost" onClick={() => setCurrent(null)} disabled={busy}>{copy.cancel}</Button>
              <Button onClick={() => void save(current)} disabled={busy}>
                {saving ? <Loader2 className="size-4 animate-spin" /> : <Check className="size-4" />}{copy.save}
              </Button>
            </div>
          </SheetContent>
        )}
      </Sheet>
    </section>
  )
}

function Field({ label, value, onChange, secret = false, type = 'text', placeholder }: { label: string; value: string; onChange: (value: string) => void; secret?: boolean; type?: string; placeholder?: string }) {
  const id = useId()
  return <div className="space-y-2"><Label htmlFor={id}>{label}</Label>{secret ? <PasswordInput id={id} autoComplete="new-password" value={value} onChange={(event) => onChange(event.target.value)} placeholder={placeholder} /> : <Input id={id} type={type} value={value} onChange={(event) => onChange(event.target.value)} placeholder={placeholder} />}</div>
}

function EventToggle({ label, checked, onCheckedChange }: { label: string; checked: boolean; onCheckedChange: (checked: boolean) => void }) {
  return <div className="flex items-center justify-between min-h-11 gap-3 text-sm"><span>{label}</span><Switch aria-label={label} checked={checked} onCheckedChange={onCheckedChange} /></div>
}
