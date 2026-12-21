import type { ReactNode } from 'react'

/** Secondary helper text under an input, referenced via aria-describedby. */
export function Hint({ id, children }: { id?: string; children: ReactNode }) {
  return (
    <p id={id} className="text-2xs text-fg-subtle">
      {children}
    </p>
  )
}
