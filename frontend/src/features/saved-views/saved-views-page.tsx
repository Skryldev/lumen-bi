import { Bookmark, ChevronLeft, ChevronRight, Copy, Pencil, Play, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router-dom'
import { toast } from 'sonner'
import {
  useCreateSavedView,
  useDeleteSavedView,
  useDuplicateSavedView,
  useListSavedViews,
  useUpdateSavedView,
} from '@/api/generated/saved-views/saved-views'
import type { SavedView } from '@/api/generated/model'
import { EmptyState, ErrorState } from '@/components/states/state-components'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import {
  Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Skeleton } from '@/components/ui/skeleton'
import { useUiStore } from '@/stores/ui'
import { formatDate } from '@/lib/format/dates'
import { useSession } from '@/features/auth/session-context'

const PAGE_SIZE = 50

/**
 * Saved views (V2 §10.10): named, re-runnable query specs. Everyone sees
 * their own views plus workspace ones; owners and admins edit and delete,
 * editors duplicate.
 */
export default function SavedViewsPage() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const session = useSession()
  const locale = useUiStore((s) => s.locale)
  const isAdmin = session?.user.role === 'admin'

  const [page, setPage] = useState(1)
  const viewsQuery = useListSavedViews({ page, page_size: PAGE_SIZE })
  const list = viewsQuery.data?.status === 200 ? viewsQuery.data.data : undefined

  const invalidate = () => { void viewsQuery.refetch() }
  const duplicate = useDuplicateSavedView({ mutation: { onSuccess: () => { toast.success(t('views.duplicated')); invalidate() } } })
  const remove = useDeleteSavedView({ mutation: { onSuccess: () => { toast.success(t('views.deleted')); invalidate() } } })

  const [renaming, setRenaming] = useState<SavedView | null>(null)
  const [renameValue, setRenameValue] = useState('')
  const rename = useUpdateSavedView({ mutation: { onSuccess: () => { toast.success(t('views.renamed')); setRenaming(null); invalidate() } } })

  const open = (view: SavedView) => {
    // The Explore builder hydrates the view's spec through the planning
    // gate — the same run path, the same policies.
    void navigate(`/explore?view=${view.id}`)
  }

  return (
    <div className="mx-auto flex max-w-6xl flex-col gap-4">
      <div>
        <h1 className="text-lg font-semibold tracking-tight">{t('views.title')}</h1>
        <p className="text-xs text-fg-muted">{t('views.subtitle')}</p>
      </div>

      <Card>
        <CardContent className="p-0">
          {viewsQuery.isPending ? (
            <div className="flex flex-col gap-2 p-4" aria-hidden>
              {Array.from({ length: 5 }, (_, i) => (
                <Skeleton key={i} className="h-12 w-full" />
              ))}
            </div>
          ) : viewsQuery.isError ? (
            <ErrorState title={t('views.errorTitle')} message={t('views.errorDescription')} onRetry={() => { void viewsQuery.refetch() }} />
          ) : !list || list.items.length === 0 ? (
            <EmptyState icon={Bookmark} title={t('views.emptyTitle')} description={t('views.emptyDescription')} />
          ) : (
            <ul className="divide-y divide-border">
              {list.items.map((view) => {
                const own = view.owner_id === session?.user.id
                return (
                  <li key={view.id} className="flex flex-wrap items-center gap-2 px-4 py-3">
                    <div className="flex min-w-0 flex-1 flex-col gap-0.5">
                      <span className="truncate text-sm font-medium">{view.name}</span>
                      <span className="text-2xs text-fg-subtle">
                        {formatDate(view.updated_at, locale)}
                        {' · '}
                        {own ? t('views.own') : t('views.byOthers')}
                        {' · '}
                        {t(`views.visibility.${view.visibility}`)}
                        {' · '}
                        {t('views.version', { version: view.version })}
                      </span>
                    </div>
                    <div className="flex items-center gap-1">
                      <Button size="sm" variant="outline" onClick={() => open(view)}>
                        <Play className="size-3.5" aria-hidden /> {t('views.open')}
                      </Button>
                      {(own || isAdmin) && (
                        <>
                          <Button size="icon" variant="ghost" aria-label={t('views.rename')} onClick={() => { setRenaming(view); setRenameValue(view.name) }}>
                            <Pencil className="size-4" aria-hidden />
                          </Button>
                          <Button
                            size="icon"
                            variant="ghost"
                            aria-label={t('views.delete')}
                            onClick={() => { remove.mutate({ id: view.id }) }}
                          >
                            <Trash2 className="size-4" aria-hidden />
                          </Button>
                        </>
                      )}
                      {session?.user.role !== 'viewer' && (
                        <Button size="icon" variant="ghost" aria-label={t('views.duplicate')} onClick={() => { duplicate.mutate({ id: view.id }) }}>
                          <Copy className="size-4" aria-hidden />
                        </Button>
                      )}
                    </div>
                  </li>
                )
              })}
            </ul>
          )}
        </CardContent>
      </Card>

      <div className="flex items-center justify-between text-xs text-fg-muted">
        <span>{t('views.total', { total: formatTotal(list?.total ?? 0) })}</span>
        <div className="flex gap-1">
          <Button size="icon" variant="outline" disabled={page <= 1} onClick={() => setPage((p) => p - 1)} aria-label={t('common.previousPage')}>
            <ChevronLeft aria-hidden className="size-4" />
          </Button>
          <Button size="icon" variant="outline" disabled={list ? page >= Math.max(1, Math.ceil(list.total / PAGE_SIZE)) : true} onClick={() => setPage((p) => p + 1)} aria-label={t('common.nextPage')}>
            <ChevronRight aria-hidden className="size-4" />
          </Button>
        </div>
      </div>

      <Dialog open={renaming !== null} onOpenChange={(open) => { if (!open) setRenaming(null) }}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t('views.renameTitle')}</DialogTitle>
          </DialogHeader>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="view-rename">{t('views.nameLabel')}</Label>
            <Input id="view-rename" value={renameValue} onChange={(e) => setRenameValue(e.target.value)} maxLength={200} />
            <Badge variant="outline">{renaming ? t('views.version', { version: renaming.version }) : ''}</Badge>
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={() => setRenaming(null)}>{t('common.cancel')}</Button>
            <Button
              disabled={renameValue.trim() === '' || rename.isPending}
              onClick={() => { if (renaming) rename.mutate({ id: renaming.id, data: { name: renameValue.trim() } }) }}
            >
              {t('views.renameConfirm')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}

function formatTotal(total: number): string {
  return new Intl.NumberFormat().format(total)
}
