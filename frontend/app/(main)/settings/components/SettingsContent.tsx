'use client'

import { ExecutorUpdateDot, ExecutorUpdatePanel } from '@/components/ExecutorUpdatePanel'
import { useRouter, usePathname, useSearchParams } from 'next/navigation'
import { type ReactNode, useContext, useCallback, useEffect, useState } from 'react'
import { Select, SelectContent, SelectGroup, SelectLabel, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { ArrowLeft, Server, PlugZap, ScrollText, Settings, Key, BookOpen, Bell, Palette, FileText, Languages, RefreshCw, Bot, ArrowLeftRight, Trash2, Shield, Gauge } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { SettingsBackContext } from './SettingsBackContext'
import { ScanConfigTab } from './ScanConfigTab'
import { ApiKeysTab } from './ApiKeysTab'
import { AIConfigTab } from './AIConfigTab'
import { DictTab } from './DictTab'
import { NotificationTab } from './NotificationTab'
import { ThemeTab } from './ThemeTab'
import { ScanTemplateTab } from './ScanTemplateTabV2'
import { ConfigMigrationTab } from './ConfigMigrationTab'
import { LanguageTab } from './LanguageTab'
import { SystemUpdateTab } from './SystemUpdateTab'
import { DataCleanupTab } from './DataCleanupTab'
import { ExecutionEnvironmentTab } from './ExecutionEnvironmentTab'
import { TokenUsageTab } from './TokenUsageTab'
import { useI18n } from '@/lib/i18n'
import dynamic from 'next/dynamic'
import { isDesktopRuntime } from '@/lib/desktop'
import { BackendLogsTab } from './BackendLogsTab'

const AgentsTab = dynamic(() => import('../../scan/vuln-scan/agents/page'))
const McpTab = dynamic(() => import('../../platform/mcp/page'))

const SETTINGS_TAB_VALUES = ['scan', 'space', 'ai', 'token-usage', 'mcp', 'execution', 'notification', 'dict', 'appearance', 'template', 'migration', 'language', 'logs', 'update', 'cleanup']
const LEGACY_SETTINGS_TAB_ALIASES: Record<string, string> = { dingtalk: 'notification' }

function CenteredSettingsTab({ value, title, description, children }: {
  value: string
  title: string
  description?: string
  children: ReactNode
}) {
  return (
    <TabsContent value={value} className="scan-panel-enter mx-auto w-full max-w-[960px] space-y-6">
      <header className="space-y-1">
        <h2 className="text-xl font-semibold tracking-tight">{title}</h2>
        {description && <p className="text-sm leading-6 text-muted-foreground">{description}</p>}
      </header>
      {children}
    </TabsContent>
  )
}

export function SettingsContent() {
  const { t } = useI18n()
  const onBack = useContext(SettingsBackContext)
  const backButton = onBack && (
    <Button variant="ghost" onClick={onBack} aria-label={t.settings.backToApp}
      className="size-11 shrink-0 gap-2 p-0 md:mb-5 md:h-9 md:w-full md:justify-start md:px-3">
      <ArrowLeft className="size-4" />
      <span className="hidden md:inline">{t.settings.backToApp}</span>
    </Button>
  )
  const router = useRouter()
  const pathname = usePathname()
  const searchParams = useSearchParams()
  const requestQuery = searchParams.toString()
  const [desktop, setDesktop] = useState<boolean>()
  useEffect(() => { void isDesktopRuntime().then(setDesktop) }, [])
  const groups = [
    { title: t.settings.groups.preferences, items: [
      { value: 'appearance', label: t.settings.tabs.theme, icon: Palette },
      { value: 'language', label: t.settings.tabs.language, icon: Languages },
      { value: 'notification', label: t.settings.tabs.notification, icon: Bell },
    ] },
    { title: t.settings.groups.scan, items: [
      { value: 'scan', label: t.settings.tabs.scan, icon: Settings },
      { value: 'space', label: t.settings.tabs.apiKeys, icon: Key },
      { value: 'dict', label: t.settings.tabs.dict, icon: BookOpen },
      { value: 'template', label: t.settings.tabs.template, icon: FileText },
    ] },
    { title: t.settings.groups.ai, items: [
      { value: 'ai', label: t.settings.tabs.ai, icon: Bot },
      { value: 'token-usage', label: t.settings.tabs.tokenUsage, icon: Gauge },
      { value: 'mcp', label: t.settings.tabs.mcp, icon: PlugZap },
      { value: 'execution', label: t.settings.tabs.execution, icon: Shield },
    ] },
    { title: t.settings.groups.system, items: [
      ...(desktop === false ? [{ value: 'agents', label: t.settings.tabs.agents, icon: Server }] : []),
      { value: 'logs', label: t.settings.tabs.logs, icon: ScrollText },
      { value: 'update', label: t.settings.tabs.update, icon: RefreshCw },
    ] },
    { title: t.settings.groups.data, items: [
      { value: 'migration', label: t.settings.tabs.migration, icon: ArrowLeftRight },
      { value: 'cleanup', label: t.settings.tabs.dataCleanup, icon: Trash2 },
    ] },
  ]
  const validTab = useCallback((value: string) => SETTINGS_TAB_VALUES.includes(value) ||
    (value === 'agents' && desktop === false), [desktop])
  const requestedTab = new URLSearchParams(requestQuery).get('tabs')
  const normalizedTab = requestedTab ? LEGACY_SETTINGS_TAB_ALIASES[requestedTab] || requestedTab : ''
  const activeTab = validTab(normalizedTab) ? normalizedTab : 'scan'
  useEffect(() => {
    if (requestedTab && normalizedTab !== requestedTab && LEGACY_SETTINGS_TAB_ALIASES[requestedTab]) {
      const params = new URLSearchParams(requestQuery)
      params.set('tabs', normalizedTab)
      router.replace(`${pathname}?${params.toString()}`, { scroll: false })
    }
  }, [normalizedTab, pathname, requestQuery, requestedTab, router])
  const handleTabChange = (value: string) => {
    if (!validTab(value)) return
    const params = new URLSearchParams(window.location.search)
    params.set('tabs', value)
    router.replace(`${pathname}?${params.toString()}`, { scroll: false })
  }

  return (
    <Tabs orientation="vertical" value={activeTab} onValueChange={handleTabChange} className="settings-content h-full min-h-0 min-w-0 flex-1 flex-col gap-0 md:flex-row md:items-stretch">
      <div className="flex shrink-0 items-center gap-2 border-b border-border/70 bg-background p-3 md:hidden">
        {backButton}
        <Select value={activeTab} onValueChange={handleTabChange}>
          <SelectTrigger aria-label={t.settings.category} className="h-11 min-w-0 flex-1">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {groups.map(({ title, items }) => (
              <SelectGroup key={title}>
                <SelectLabel>{title}</SelectLabel>
                {items.map(({ value, label, icon: Icon }) => (
                  <SelectItem key={value} value={value} className="min-h-11">
                    <span className="flex items-center gap-2"><Icon className="size-4 shrink-0" />{label}{(value === 'execution' || value === 'update') && <ExecutorUpdateDot />}</span>
                  </SelectItem>
                ))}
              </SelectGroup>
            ))}
          </SelectContent>
        </Select>
      </div>
      <aside className="hidden h-full min-h-0 w-64 shrink-0 flex-col border-r border-border/70 bg-card/50 p-3 md:flex">
        {backButton}
        <TabsList
          data-settings-navigation="true"
          className="flex h-auto min-h-0 w-full flex-col items-stretch justify-start gap-5 overflow-y-auto overscroll-contain border-0 bg-transparent p-0 shadow-none"
        >
          {groups.map(({ title, items }) => (
            <div key={title} role="group" aria-label={title} className="flex shrink-0 flex-col gap-0.5">
              <div className="px-3 pb-1 text-xs font-medium text-muted-foreground">{title}</div>
              {items.map(({ value, label, icon: Icon }) => (
                <TabsTrigger key={value} value={value}
                  className="h-9 w-full flex-none justify-start gap-2 px-3 data-[state=active]:border-transparent data-[state=active]:bg-muted data-[state=active]:shadow-none">
                  <Icon className="size-4" />{label}{(value === 'execution' || value === 'update') && <ExecutorUpdateDot />}
                </TabsTrigger>
              ))}
            </div>
          ))}
        </TabsList>
      </aside>
      <section key={activeTab} className={`min-h-0 min-w-0 flex-1 overflow-y-auto overscroll-contain ${
        activeTab === 'agents' || activeTab === 'mcp' ? '' : 'p-3 pb-[max(12px,env(safe-area-inset-bottom))] md:p-6'
      }`}>
          {desktop === false && <TabsContent value="agents" className="m-0"><AgentsTab /></TabsContent>}
          <TabsContent value="mcp" className="m-0 h-full min-w-0"><McpTab /></TabsContent>
          <TabsContent value="logs" className="m-0 h-full min-w-0 md:h-auto"><BackendLogsTab /></TabsContent>
          {/* 扫描配置 */}
          <TabsContent value="scan" className="m-0 mx-auto w-full max-w-[960px] scan-panel-enter">
            <ScanConfigTab />
          </TabsContent>

          {/* API密钥配置 */}
          <TabsContent value="space" className="m-0 mx-auto w-full max-w-[960px] scan-panel-enter">
            <ApiKeysTab />
          </TabsContent>

          {/* AI配置 */}
          <TabsContent value="ai" className="m-0 mx-auto w-full max-w-[960px] scan-panel-enter">
            <AIConfigTab />
          </TabsContent>

          {/* 用量统计 */}
          <TabsContent value="token-usage" className="m-0 scan-panel-enter">
            <TokenUsageTab />
          </TabsContent>

          {/* 执行环境 */}
          <CenteredSettingsTab value="execution" title={t.executionEnvironment.title} description={t.executionEnvironment.description}>
            <ExecutionEnvironmentTab />
          </CenteredSettingsTab>

          {/* 字典管理 */}
          <TabsContent value="dict" className="m-0 scan-panel-enter xl:h-full">
            <DictTab />
          </TabsContent>

          {/* 通知配置 */}
          <CenteredSettingsTab value="notification" title={t.settings.tabs.notification}>
            <NotificationTab />
          </CenteredSettingsTab>

          {/* 主题设置 */}
          <CenteredSettingsTab value="appearance" title={t.theme.title} description={t.theme.description}>
            <ThemeTab />
          </CenteredSettingsTab>

          {/* 扫描模板管理 */}
          <TabsContent value="template" className="m-0 scan-panel-enter">
            <ScanTemplateTab />
          </TabsContent>

          {/* 配置迁移 */}
          <CenteredSettingsTab value="migration" title={t.configMigration.title} description={t.configMigration.description}>
            <ConfigMigrationTab />
          </CenteredSettingsTab>

          {/* 语言设置 */}
          <CenteredSettingsTab value="language" title={t.language.title} description={t.language.description}>
            <LanguageTab />
          </CenteredSettingsTab>

          {/* 系统更新 */}
          <CenteredSettingsTab value="update" title={t.settings.tabs.update}>
            <ExecutorUpdatePanel />
            <SystemUpdateTab />
          </CenteredSettingsTab>

          {/* 数据清理 */}
          <CenteredSettingsTab value="cleanup" title={t.dataCleanup.title} description={t.dataCleanup.description}>
            <DataCleanupTab />
          </CenteredSettingsTab>
      </section>
    </Tabs>
  )
}
