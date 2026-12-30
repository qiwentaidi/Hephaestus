import { Minus, TrendingDown, TrendingUp } from 'lucide-react'
import { cn } from '@/lib/utils'
import type { MetricDelta } from '../metrics'

interface ChangeSummaryRowProps {
  direction: MetricDelta['direction']
  isVulnerability?: boolean
  text: string
  className: string
}

export function ChangeSummaryRow({ direction, isVulnerability, text, className }: ChangeSummaryRowProps) {
  const Icon = direction === 'down' ? TrendingDown : direction === 'up' ? TrendingUp : Minus
  const tone = !isVulnerability || direction === 'flat'
    ? 'neutral'
    : direction === 'down' ? 'improved' : 'worse'

  return (
    <div className="flex items-center gap-2 py-2">
      <span
        data-icon-surface={tone}
        className={cn(
          'grid h-6 w-6 shrink-0 place-items-center rounded-md',
          tone === 'improved' && 'bg-emerald-500/10 text-emerald-700 dark:text-emerald-300',
          tone === 'worse' && 'bg-red-500/10 text-red-700 dark:text-red-300',
          tone === 'neutral' && 'bg-muted text-muted-foreground',
        )}
      >
        <Icon className="h-3 w-3" />
      </span>
      <p className={cn('min-w-0 leading-relaxed text-foreground/80', className)}>{text}</p>
    </div>
  )
}
