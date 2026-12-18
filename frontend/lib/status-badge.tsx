import { Badge } from '@/components/ui/badge'
import { cn } from '@/lib/utils'
import { Loader2 } from 'lucide-react'

const statusBadgeBase =
	'bg-transparent px-2 py-0.5 rounded-md font-medium border'

export function getStatusBadgeClassName(status: number) {
	if (status >= 200 && status < 300) {
		return cn(statusBadgeBase, 'border-emerald-500/35 text-emerald-700 dark:text-emerald-300 bg-emerald-500/10')
	}
	if (status >= 300 && status < 400) {
		return cn(statusBadgeBase, 'border-blue-500/35 text-blue-700 dark:text-blue-300 bg-blue-500/10')
	}
	if (status >= 400 && status < 500) {
		return cn(statusBadgeBase, 'border-amber-500/35 text-amber-700 dark:text-amber-300 bg-amber-500/10')
	}
	if (status >= 500) {
		return cn(statusBadgeBase, 'border-red-500/35 text-red-700 dark:text-red-300 bg-red-500/10')
	}
	return cn(statusBadgeBase, 'border-slate-500/35 text-slate-700 dark:text-slate-300 bg-slate-500/10')
}

export interface TaskStatusLabels {
	pending: string
	running: string
	pausing?: string
	paused?: string
	recovering?: string
	deleting?: string
	completed: string
	failed: string
	cancelled: string
}

export function getStatusBadge(status: string, labels?: TaskStatusLabels) {
	const fallbackLabels: TaskStatusLabels = {
		pending: 'Pending',
		running: 'Running',
		pausing: 'Pausing',
		paused: 'Paused',
		recovering: 'Recovering',
		deleting: 'Deleting',
		completed: 'Completed',
		failed: 'Failed',
		cancelled: 'Cancelled',
	}
	const statusLabels = labels || fallbackLabels
	switch (status) {
		case 'pending':
			return <Badge variant="outline" className="border-amber-500/35 bg-amber-500/10 text-amber-700 dark:text-amber-300">{statusLabels.pending}</Badge>
		case 'running':
			return <Badge variant="outline" className="border-primary/25 bg-primary/10 text-primary">{statusLabels.running}</Badge>
		case 'pausing':
			return (
				<Badge variant="outline" className="border-amber-500/35 bg-amber-500/10 text-amber-700 dark:text-amber-300">
					<span className="inline-flex items-center gap-1.5">
						<Loader2 className="h-3 w-3 animate-spin" />
						{statusLabels.pausing || fallbackLabels.pausing}
					</span>
				</Badge>
			)
		case 'paused':
			return <Badge variant="outline" className="border-blue-500/35 bg-blue-500/10 text-blue-700 dark:text-blue-300">{statusLabels.paused || fallbackLabels.paused}</Badge>
		case 'recovering':
			return <Badge variant="outline" className="border-purple-500/35 bg-purple-500/10 text-purple-700 dark:text-purple-300">{statusLabels.recovering || fallbackLabels.recovering}</Badge>
		case 'deleting':
			return (
				<Badge variant="outline" className="border-slate-500/35 bg-slate-500/10 text-slate-700 dark:text-slate-300">
					<span className="inline-flex items-center gap-1.5">
						<Loader2 className="h-3 w-3 animate-spin" />
						{statusLabels.deleting || fallbackLabels.deleting}
					</span>
				</Badge>
			)
		case 'completed':
			return <Badge variant="outline" className="border-emerald-500/35 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300">{statusLabels.completed}</Badge>
		case 'failed':
			return <Badge variant="outline" className="border-red-500/35 bg-red-500/10 text-red-700 dark:text-red-300">{statusLabels.failed}</Badge>
		case 'cancelled':
			return <Badge variant="outline" className="border-slate-500/35 bg-slate-500/10 text-slate-700 dark:text-slate-300">{statusLabels.cancelled}</Badge>
		default:
			return <Badge variant="outline">{status}</Badge>
	}
}

export function StatusBadge({
	status,
	className,
}: {
	status: number
	className?: string
}) {
	return (
		<Badge variant="outline" className={cn(getStatusBadgeClassName(status), className)}>
			{status}
		</Badge>
	)
}
