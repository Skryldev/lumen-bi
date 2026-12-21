import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Check, Copy, Link2, Loader2, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import {
  createShareLink,
  getListShareLinksQueryKey,
  revokeShareLink,
  useListShareLinks,
} from '@/api/generated/shares/shares'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Skeleton } from '@/components/ui/skeleton'
import { describeExploreError } from '@/features/explore/explore-shared'
import { formatDate } from '@/lib/format/dates'
import { useUiStore } from '@/stores/ui'

/**
 * Share dialog: create public links (expiry 1h / 24h / 7d / never) and
 * revoke existing ones. The raw token is shown exactly once — the server
 * stores only its hash — so it is copied to the clipboard while displayed.
 * Share mutations never invalidate dashboard data; only the link list
 * refetches.
 */

const EXPIRY_CHOICES = [
  { hours: 1, labelKey: 'dashboards.shareExpiry1h' },
  { hours: 24, labelKey: 'dashboards.shareExpiry24h' },
  { hours: 168, labelKey: 'dashboards.shareExpiry7d' },
  { hours: 0, labelKey: 'dashboards.shareExpiryNever' },
] as const

export function ShareDialog({ dashboardId, onClose }: { dashboardId: string; onClose: () => void }) {
  const { t } = useTranslation()
  const locale = useUiStore((s) => s.locale)
  const queryClient = useQueryClient()
  const [expiryHours, setExpiryHours] = useState<number>(24)
  /** Raw token from the most recent create — cleared once dismissed. */
  const [created, setCreated] = useState<{ token: string; urlPath: string } | null>(null)
  const [copied, setCopied] = useState(false)

  const linksQuery = useListShareLinks(dashboardId)
  const links = linksQuery.data?.status === 200 ? linksQuery.data.data.items : undefined

  const refetchLinks = () => {
    void queryClient.invalidateQueries({ queryKey: getListShareLinksQueryKey(dashboardId) })
  }

  const createMutation = useMutation({
    mutationFn: () => createShareLink(dashboardId, { expires_in_hours: expiryHours }),
    onSuccess: (res) => {
      if (res.status !== 201) return
      setCreated({ token: res.data.token, urlPath: res.data.url_path })
      setCopied(false)
      refetchLinks()
    },
    onError: (error) => {
      toast.error(describeExploreError(error, t, 'dashboards.shareErrorCreate'))
    },
  })

  const revokeMutation = useMutation({
    mutationFn: (linkId: string) => revokeShareLink(linkId),
    onSuccess: (res) => {
      if (res.status !== 204) return
      refetchLinks()
      toast.success(t('dashboards.shareRevokedToast'))
    },
    onError: (error) => {
      toast.error(describeExploreError(error, t, 'dashboards.shareErrorRevoke'))
    },
  })

  const copyToken = async () => {
    if (created === null) return
    try {
      await navigator.clipboard.writeText(created.token)
      setCopied(true)
    } catch {
      toast.error(t('dashboards.shareCopyFailed'))
    }
  }

  const fullUrl = created !== null ? `${window.location.origin}${created.urlPath}` : ''

  return (
    <Dialog
      open
      onOpenChange={(next) => {
        if (!next) onClose()
      }}
    >
      <DialogContent aria-describedby="share-desc" className="max-w-lg">
        <DialogHeader>
          <DialogTitle>{t('dashboards.shareTitle')}</DialogTitle>
          <DialogDescription id="share-desc">{t('dashboards.shareDescription')}</DialogDescription>
        </DialogHeader>

        <div className="flex flex-col gap-4">
          <div className="flex items-end gap-2">
            <div className="flex flex-1 flex-col gap-1">
              <Label htmlFor="share-expiry">{t('dashboards.shareExpiryLabel')}</Label>
              <Select
                value={String(expiryHours)}
                onValueChange={(next) => setExpiryHours(Number(next))}
              >
                <SelectTrigger id="share-expiry" className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {EXPIRY_CHOICES.map((choice) => (
                    <SelectItem key={choice.hours} value={String(choice.hours)}>
                      {t(choice.labelKey)}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
            <Button disabled={createMutation.isPending} onClick={() => createMutation.mutate()}>
              {createMutation.isPending ? (
                <Loader2 className="animate-spin" aria-hidden />
              ) : (
                <Link2 aria-hidden />
              )}
              {t('dashboards.shareCreateLink')}
            </Button>
          </div>

          {created !== null && (
            <div className="flex flex-col gap-2 rounded-lg border border-primary/40 bg-primary-subtle p-3">
              <p className="text-2xs font-medium text-primary">{t('dashboards.shareTokenOnce')}</p>
              <div className="flex items-center gap-2">
                <code
                  className="min-w-0 flex-1 truncate rounded bg-surface px-2 py-1 font-mono text-2xs text-fg"
                  dir="ltr"
                >
                  {created.token}
                </code>
                <Button size="sm" variant="outline" onClick={() => void copyToken()}>
                  {copied ? <Check aria-hidden /> : <Copy aria-hidden />}
                  {copied ? t('common.copied') : t('common.copy')}
                </Button>
              </div>
              <p className="text-2xs text-fg-muted" dir="ltr">
                {fullUrl}
              </p>
              <Button size="sm" variant="ghost" className="self-end" onClick={() => setCreated(null)}>
                {t('dashboards.shareTokenDone')}
              </Button>
            </div>
          )}

          <div className="flex flex-col gap-2">
            <h3 className="text-2xs font-semibold uppercase tracking-wide text-fg-subtle">
              {t('dashboards.shareLinksTitle')}
            </h3>
            {linksQuery.isPending ? (
              <div className="flex flex-col gap-2" aria-busy="true">
                <Skeleton className="h-8 w-full" />
                <Skeleton className="h-8 w-full" />
              </div>
            ) : links === undefined || links.length === 0 ? (
              <p className="text-2xs text-fg-subtle">{t('dashboards.shareNoLinks')}</p>
            ) : (
              <ul className="flex flex-col gap-1.5">
                {links.map((link) => (
                  <li
                    key={link.id}
                    className="flex flex-wrap items-center gap-2 rounded-md border border-border px-2 py-1.5"
                  >
                    <Badge variant="outline">
                      {link.revoked_at !== null
                        ? t('dashboards.shareRevokedBadge')
                        : link.expires_at === null
                          ? t('dashboards.shareExpiryNever')
                          : t('dashboards.shareExpiresAt', {
                              at: formatDate(link.expires_at ?? '', locale, 'dateTime'),
                            })}
                    </Badge>
                    <span className="text-2xs text-fg-subtle">
                      {t('dashboards.shareCreatedAt', { at: formatDate(link.created_at, locale, 'medium') })}
                    </span>
                    {link.revoked_at === null && (
                      <Button
                        variant="ghost"
                        size="icon"
                        className="ms-auto text-danger hover:bg-danger-subtle hover:text-danger"
                        aria-label={t('dashboards.shareRevoke')}
                        disabled={revokeMutation.isPending}
                        onClick={() => revokeMutation.mutate(link.id)}
                      >
                        <Trash2 aria-hidden />
                      </Button>
                    )}
                  </li>
                ))}
              </ul>
            )}
          </div>
        </div>
      </DialogContent>
    </Dialog>
  )
}

export default ShareDialog
