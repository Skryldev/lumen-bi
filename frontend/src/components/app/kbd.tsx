import { cn } from '@/lib/utils'

/** Renders a keyboard sequence like "g then d" or "?" with styled keys. */
export function KbdHint({ keys, className }: { keys: string; className?: string }) {
  const parts = keys.split(' ')
  return (
    <span className={cn('inline-flex items-center gap-1', className)} dir="ltr">
      {parts.map((part, i) => (
        <span key={`${part}-${i}`} className="inline-flex items-center gap-1">
          {i > 0 && <span className="text-2xs text-fg-subtle">→</span>}
          <kbd className="rounded border border-border bg-surface-2 px-1.5 py-0.5 font-mono text-2xs text-fg-muted">
            {part}
          </kbd>
        </span>
      ))}
    </span>
  )
}
