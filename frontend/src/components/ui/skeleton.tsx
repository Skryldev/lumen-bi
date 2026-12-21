import { cn } from '@/lib/utils'

/** Loading placeholder shaped like the content it replaces. */
function Skeleton({ className, ...props }: React.HTMLAttributes<HTMLDivElement>) {
  return (
    <div
      aria-hidden
      className={cn('animate-pulse rounded-md bg-surface-2', className)}
      {...props}
    />
  )
}

export { Skeleton }
