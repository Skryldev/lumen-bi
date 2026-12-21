import { useEffect, useRef } from 'react'
import { create } from 'zustand'
import { useTranslation } from 'react-i18next'
import { Dialog, DialogContent, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { KbdHint } from '@/components/app/kbd'
import type { ReactNode } from 'react'

/**
 * Keyboard shortcut system: single-key commands plus two-key sequences
 * ("g d", "g c"). Sequences start with a leader key and complete within 1s.
 * Disabled while typing in inputs, textareas, selects or contenteditable.
 */

interface Shortcut {
  id: string
  keys: string // e.g. "?", "g d", "n"
  execute: () => void
}

interface ShortcutStoreState {
  open: boolean
  setOpen: (open: boolean) => void
}

const useShortcutStore = create<ShortcutStoreState>((set) => ({
  open: false,
  setOpen: (open) => set({ open }),
}))

export function registerShortcuts(entries: Array<Omit<Shortcut, 'execute'> & { execute?: () => void }>): void {
  entries.forEach((entry) => {
    const existing = registry.findIndex((s) => s.id === entry.id)
    if (existing >= 0) registry.splice(existing, 1)
    if (entry.execute) registry.push({ id: entry.id, keys: entry.keys, execute: entry.execute })
  })
}

const registry: Shortcut[] = []

/** Global handler — mounted once in App. */
export function useShortcuts(execute: (id: string) => void): void {
  const pendingLeader = useRef<string | null>(null)
  const timer = useRef<number | null>(null)

  useEffect(() => {
    const handler = (e: KeyboardEvent) => {
      const target = e.target as HTMLElement | null
      const typing =
        target &&
        (target.tagName === 'INPUT' ||
          target.tagName === 'TEXTAREA' ||
          target.tagName === 'SELECT' ||
          target.isContentEditable)
      if (typing || e.metaKey || e.ctrlKey || e.altKey) return

      const key = e.key === ' ' ? 'space' : e.key.toLowerCase()

      if (pendingLeader.current) {
        const combo = `${pendingLeader.current} ${key}`
        pendingLeader.current = null
        if (timer.current) window.clearTimeout(timer.current)
        const match = registry.find((s) => s.keys === combo)
        if (match) {
          e.preventDefault()
          execute(match.id)
        }
        return
      }

      // A key that starts a sequence ("g") waits for its second key.
      if (registry.some((s) => s.keys.startsWith(`${key} `))) {
        pendingLeader.current = key
        timer.current = window.setTimeout(() => (pendingLeader.current = null), 1000)
        return
      }

      const match = registry.find((s) => s.keys === key)
      if (match) {
        e.preventDefault()
        execute(match.id)
      }
    }
    window.addEventListener('keydown', handler)
    return () => window.removeEventListener('keydown', handler)
  }, [execute])
}

/** Cheat-sheet dialog, opened with `?`. */
export function ShortcutCheatSheet(): ReactNode {
  const { t } = useTranslation()
  const open = useShortcutStore((s) => s.open)
  const setOpen = useShortcutStore((s) => s.setOpen)
  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogContent aria-describedby={undefined} className="max-w-sm">
        <DialogHeader>
          <DialogTitle>{t('shortcuts.title')}</DialogTitle>
        </DialogHeader>
        <dl className="grid grid-cols-1 gap-2 text-xs">
          {[
            { keys: 'g d', label: t('shortcuts.goDashboards') },
            { keys: 'g c', label: t('shortcuts.goCharts') },
            { keys: 'g h', label: t('shortcuts.goHome') },
            { keys: 'n', label: t('shortcuts.newThing') },
            { keys: '?', label: t('shortcuts.showThis') },
          ].map((row) => (
            <div key={row.keys} className="flex items-center justify-between gap-4">
              <dt className="text-fg-muted">{row.label}</dt>
              <dd>
                <KbdHint keys={row.keys} />
              </dd>
            </div>
          ))}
        </dl>
      </DialogContent>
    </Dialog>
  )
}

/** Programmatic open (used by App's shortcut executor). */
export function setCheatsheetOpen(open: boolean): void {
  useShortcutStore.getState().setOpen(open)
}
