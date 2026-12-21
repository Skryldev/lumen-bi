import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Copy, LayoutDashboard, Loader2, Plus, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router-dom'
import { toast } from 'sonner'
import { ApiError } from '@/api/client'
import {
  createDashboard,
  deleteDashboard,
  duplicateDashboard,
  getListDashboardsQueryKey,
  useListDashboards,
} from '@/api/generated/dashboards/dashboards'
import type {
  DashboardCreateVisibility,
  DashboardSummary,
} from '@/api/generated/model'
import { EmptyState, ErrorState } from '@/components/states/state-components'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Skeleton } from '@/components/ui/skeleton'
import { useSession } from '@/features/auth/session'
import { describeExploreError, VISIBILITIES, VISIBILITY_LABEL_KEYS } from '@/features/explore/explore-shared'
import { formatDate } from '@/lib/format/dates'
import { formatNumber } from '@/lib/format/numbers'
import { useUiStore } from '@/stores/ui'

/**
 * Dashboards list: every dashboard visible to the caller (own + workspace)
 * as a card grid with create / duplicate / delete. Clicking a card opens the
 * dashboard grid at /dashboards/:id.
 */

const PAGE_SIZE = 100

export default function DashboardsListPage() {
  const { t } = useTranslation()
  const locale = useUiStore((s) => s.locale)
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const { user } = useSession()
  const isAdmin = user?.role === 'admin'

  const [createOpen, setCreateOpen] = useState(false)
  const [deleteTarget, setDeleteTarget] = useState<DashboardSummary | null>(null)

  const dashboardsQuery = useListDashboards({ page: 1, page_size: PAGE_SIZE })
  const list = dashboardsQuery.data?.status === 200 ? dashboardsQuery.data.data : undefined

  const canManage = (dashboard: DashboardSummary) => dashboard.owner_id === user?.id || isAdmin === true

  const invalidate = () => {
    void queryClient.invalidateQueries({ queryKey: getListDashboardsQueryKey() })
  }

  const deleteMutation = useMutation({
    mutationFn: (id: string) => deleteDashboard(id),
    onSuccess: (res) => {
      if (res.status !== 204) return
      invalidate()
      setDeleteTarget(null)
      toast.success(t('dashboards.deletedToast'))
    },
    onError: (error) => {
      toast.error(describeExploreError(error, t, 'dashboards.errorDelete'))
    },
  })

  const duplicateMutation = useMutation({
    mutationFn: (id: string) => duplicateDashboard(id),
    onSuccess: (res) => {
      if (res.status !== 201) return
      invalidate()
      toast.success(t('dashboards.duplicatedToast', { name: res.data.name }))
      navigate(`/dashboards/${res.data.id}`)
    },
    onError: (error) => {
      toast.error(describeExploreError(error, t, 'dashboards.errorDuplicate'))
    },
  })

  const openDashboard = (id: string) => navigate(`/dashboards/${id}`)

  return (
    <div className="mx-auto flex max-w-6xl flex-col gap-4">
      <div className="flex flex-wrap items-center gap-3">
        <div>
          <h1 className="text-lg font-semibold tracking-tight">{t('dashboards.title')}</h1>
          <p className="text-xs text-fg-muted">{t('dashboards.subtitle')}</p>
        </div>
        {list !== undefined && (
          <Badge variant="secondary" className="ms-auto">
            {formatNumber(list.total)}
          </Badge>
        )}
        <Button size="sm" onClick={() => setCreateOpen(true)}>
          <Plus aria-hidden /> {t('dashboards.createTitle')}
        </Button>
      </div>

      {dashboardsQuery.isError ? (
        <ErrorState
          title={t('states.errorTitle')}
          {...(dashboardsQuery.error instanceof ApiError ? { requestId: dashboardsQuery.error.requestId } : {})}
          onRetry={() => void dashboardsQuery.refetch()}
        />
      ) : dashboardsQuery.isPending ? (
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3" aria-busy="true">
          {Array.from({ length: 6 }, (_, i) => (
            <Card key={i}>
              <CardContent className="flex flex-col gap-2 p-4">
                <Skeleton className="h-4 w-2/3" />
                <Skeleton className="h-3 w-1/2" />
                <Skeleton className="h-3 w-1/3" />
              </CardContent>
            </Card>
          ))}
        </div>
      ) : list === undefined || list.items.length === 0 ? (
        <EmptyState
          icon={LayoutDashboard}
          title={t('dashboards.empty')}
          description={t('dashboards.emptyHint')}
          action={{ label: t('dashboards.emptyCta'), onClick: () => setCreateOpen(true) }}
        />
      ) : (
        <ul className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3">
          {list.items.map((dashboard) => (
            <li key={dashboard.id}>
              <Card className="h-full transition-colors hover:border-primary/40">
                <CardContent className="flex h-full flex-col gap-2 p-4">
                  <button
                    type="button"
                    className="flex min-w-0 flex-1 flex-col items-start gap-1 rounded-md text-start"
                    onClick={() => openDashboard(dashboard.id)}
                  >
                    <span className="text-xs font-medium text-fg">{dashboard.name}</span>
                    <span className="text-2xs text-fg-subtle">
                      {t('dashboards.updated', { at: formatDate(dashboard.updated_at, locale, 'medium') })}
                    </span>
                  </button>
                  <div className="mt-auto flex items-center gap-1 pt-1">
                    <Badge variant={dashboard.visibility === 'workspace' ? 'info' : 'outline'}>
                      {t(VISIBILITY_LABEL_KEYS[dashboard.visibility])}
                    </Badge>
                    {canManage(dashboard) && (
                      <span className="ms-auto flex items-center gap-1">
                        <Button
                          variant="ghost"
                          size="icon"
                          aria-label={t('dashboards.duplicateAction')}
                          disabled={duplicateMutation.isPending}
                          onClick={() => duplicateMutation.mutate(dashboard.id)}
                        >
                          <Copy aria-hidden />
                        </Button>
                        <Button
                          variant="ghost"
                          size="icon"
                          className="text-danger hover:bg-danger-subtle hover:text-danger"
                          aria-label={t('common.delete')}
                          onClick={() => setDeleteTarget(dashboard)}
                        >
                          <Trash2 aria-hidden />
                        </Button>
                      </span>
                    )}
                  </div>
                </CardContent>
              </Card>
            </li>
          ))}
        </ul>
      )}

      {createOpen && (
        <CreateDashboardDialog
          onClose={() => setCreateOpen(false)}
          onCreated={(created) => {
            setCreateOpen(false)
            invalidate()
            toast.success(t('dashboards.createdToast', { name: created.name }))
            navigate(`/dashboards/${created.id}`)
          }}
        />
      )}

      <DeleteDashboardDialog
        target={deleteTarget}
        pending={deleteMutation.isPending}
        onClose={() => setDeleteTarget(null)}
        onSubmit={(id) => deleteMutation.mutate(id)}
      />
    </div>
  )
}

function CreateDashboardDialog({
  onClose,
  onCreated,
}: {
  onClose: () => void
  onCreated: (created: { id: string; name: string }) => void
}) {
  const { t } = useTranslation()
  const [name, setName] = useState('')
  const [visibility, setVisibility] = useState<DashboardCreateVisibility>('private')
  const [formError, setFormError] = useState<string | null>(null)

  const createMutation = useMutation({
    mutationFn: (payload: { name: string; visibility: DashboardCreateVisibility }) =>
      createDashboard({ name: payload.name, visibility: payload.visibility }),
    onSuccess: (res) => {
      if (res.status !== 201) return
      onCreated({ id: res.data.id, name: res.data.name })
    },
    onError: (error) => {
      if (error instanceof ApiError && error.status === 400) {
        setFormError(error.message)
        return
      }
      toast.error(describeExploreError(error, t, 'dashboards.errorCreate'))
    },
  })

  const submit = () => {
    setFormError(null)
    const finalName = name.trim()
    if (finalName === '') {
      setFormError(t('validation.required'))
      return
    }
    createMutation.mutate({ name: finalName, visibility })
  }

  return (
    <Dialog
      open
      onOpenChange={(next) => {
        if (!next) onClose()
      }}
    >
      <DialogContent aria-describedby="dashboard-create-desc" className="max-w-md">
        <DialogHeader>
          <DialogTitle>{t('dashboards.createTitle')}</DialogTitle>
          <DialogDescription id="dashboard-create-desc">{t('dashboards.createDescription')}</DialogDescription>
        </DialogHeader>
        <div className="flex flex-col gap-3">
          <div className="flex flex-col gap-1">
            <Label htmlFor="dashboard-name">{t('dashboards.nameLabel')}</Label>
            <Input
              id="dashboard-name"
              value={name}
              onChange={(event) => setName(event.target.value)}
              maxLength={120}
              placeholder={t('dashboards.namePlaceholder')}
            />
          </div>
          <div className="flex flex-col gap-1">
            <Label htmlFor="dashboard-visibility">{t('dashboards.visibilityLabel')}</Label>
            <Select value={visibility} onValueChange={(next) => setVisibility(next as DashboardCreateVisibility)}>
              <SelectTrigger id="dashboard-visibility" className="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {VISIBILITIES.map((option) => (
                  <SelectItem key={option} value={option}>
                    {t(VISIBILITY_LABEL_KEYS[option])}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          {formError !== null && (
            <p role="alert" className="text-2xs text-danger">
              {formError}
            </p>
          )}
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            {t('common.cancel')}
          </Button>
          <Button disabled={createMutation.isPending} onClick={submit}>
            {createMutation.isPending && <Loader2 className="animate-spin" aria-hidden />}
            {t('dashboards.createSubmit')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

function DeleteDashboardDialog({
  target,
  pending,
  onClose,
  onSubmit,
}: {
  target: DashboardSummary | null
  pending: boolean
  onClose: () => void
  onSubmit: (id: string) => void
}) {
  const { t } = useTranslation()
  return (
    <Dialog
      open={target !== null}
      onOpenChange={(next) => {
        if (!next) onClose()
      }}
    >
      <DialogContent aria-describedby="dashboard-delete-desc" className="max-w-sm">
        {target && (
          <>
            <DialogHeader>
              <DialogTitle>{t('dashboards.deleteTitle')}</DialogTitle>
              <DialogDescription id="dashboard-delete-desc">
                {t('dashboards.deleteFor', { name: target.name })}
              </DialogDescription>
            </DialogHeader>
            <DialogFooter>
              <Button variant="outline" onClick={onClose}>
                {t('common.cancel')}
              </Button>
              <Button variant="destructive" disabled={pending} onClick={() => onSubmit(target.id)}>
                {pending && <Loader2 className="animate-spin" aria-hidden />}
                {t('dashboards.deleteSubmit')}
              </Button>
            </DialogFooter>
          </>
        )}
      </DialogContent>
    </Dialog>
  )
}
