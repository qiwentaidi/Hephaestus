export type TokenGroupId = 'surfaces' | 'sidebar'

export const PRIMARY_TOKENS = [
  '--primary',
  '--primary-foreground',
  '--ring',
]

export const SUCCESS_TOKENS = ['--success', '--success-foreground']

export const WARNING_TOKENS = ['--warning', '--warning-foreground']

export const INFO_TOKENS = ['--info', '--info-foreground']

export const DESTRUCTIVE_TOKENS = [
  '--destructive',
  '--destructive-foreground',
  '--error',
  '--error-foreground',
]

export const SIDEBAR_TOKENS = [
  '--sidebar',
  '--sidebar-foreground',
  '--sidebar-primary',
  '--sidebar-primary-foreground',
  '--sidebar-accent',
  '--sidebar-accent-foreground',
  '--sidebar-border',
  '--sidebar-ring',
  '--sidebar-hover',
]

export const SURFACE_TOKENS = [
  '--background',
  '--foreground',
  '--card',
  '--card-foreground',
  '--popover',
  '--popover-foreground',
  '--muted',
  '--muted-foreground',
  '--secondary',
  '--secondary-foreground',
  '--accent',
  '--accent-foreground',
  '--border',
  '--input',
  '--input-panel-bg',
  '--input-panel-bg-hover',
  '--input-panel-border',
  '--input-panel-action-bg',
  '--input-panel-action-bg-hover',
  '--input-panel-action-border',
]


export const GENERAL_TOKEN_GROUPS: Array<{ id: TokenGroupId; tokens: string[] }> = [
  { id: 'surfaces', tokens: SURFACE_TOKENS },
]
