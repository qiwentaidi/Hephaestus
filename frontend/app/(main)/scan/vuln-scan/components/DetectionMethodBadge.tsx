import { Badge } from '@/components/ui/badge'

interface DetectionMethodBadgeProps {
  principle?: boolean
  labels: { principleDetection: string; actualExploit: string }
}

export function DetectionMethodBadge({ principle, labels }: DetectionMethodBadgeProps) {
  return (
    <Badge
      variant="outline"
      className={principle
        ? 'bg-amber-500/10 border-amber-500/35 text-amber-700 dark:text-amber-300'
        : 'bg-emerald-500/10 border-emerald-500/35 text-emerald-700 dark:text-emerald-300'}
    >
      {principle ? labels.principleDetection : labels.actualExploit}
    </Badge>
  )
}
