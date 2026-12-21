import { ArrowDown, ArrowUp, GitBranch, Network, ShieldAlert, Zap } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useListCharts } from '@/api/generated/charts/charts'
import { useListDashboards } from '@/api/generated/dashboards/dashboards'
import { useListDataSources } from '@/api/generated/data-sources/data-sources'
import { useGetLatestSemanticVersion } from '@/api/generated/semantic/semantic'
import { useGetLineageGraph } from '@/api/generated/lineage/lineage'
import type { LineageNode, LineageNodeKind } from '@/api/generated/model'
import { EmptyState, ErrorState } from '@/components/states/state-components'
import { Badge } from '@/components/ui/badge'
import { Card, CardContent } from '@/components/ui/card'
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Skeleton } from '@/components/ui/skeleton'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'

type EntityKind = 'semantic_model' | 'dimension' | 'measure' | 'chart' | 'dashboard'

const KINDS: EntityKind[] = ['semantic_model', 'dimension', 'measure', 'chart', 'dashboard']

/** "c-1:chart" → ("chart", "c-1"); physical keys are not entity keys. */
function parseNodeKey(key: string): { kind: LineageNodeKind; id: string } | null {
  const i = key.lastIndexOf(':')
  if (i < 0) return null
  const kind = key.slice(i + 1) as LineageNodeKind
  const id = key.slice(0, i)
  switch (kind) {
    case 'semantic_model':
    case 'dimension':
    case 'measure':
    case 'metric':
    case 'chart':
    case 'dashboard':
      return { kind, id }
    default:
      return null
  }
}

const KIND_BADGE_VARIANTS: Record<LineageNodeKind, 'default' | 'secondary' | 'info' | 'outline' | 'warning'> = {
  data_source: 'info',
  table: 'outline',
  column: 'outline',
  semantic_model: 'default',
  dimension: 'secondary',
  measure: 'secondary',
  metric: 'warning',
  chart: 'info',
  dashboard: 'info',
}

function NodeList(props: {
  title: string
  icon: typeof ArrowUp
  nodes: LineageNode[]
  emptyKey: string
  onCenter: (kind: LineageNodeKind, id: string) => void
}) {
  const { t } = useTranslation()
  return (
    <div className="flex flex-col gap-2">
      <p className="flex items-center gap-1.5 text-xs font-semibold text-fg">
        <props.icon className="size-4 text-fg-subtle" aria-hidden />
        {props.title}
        <span className="text-2xs font-normal text-fg-subtle">({props.nodes.length})</span>
      </p>
      {props.nodes.length === 0 ? (
        <p className="text-2xs text-fg-subtle">{t(props.emptyKey)}</p>
      ) : (
        <ul className="flex flex-col gap-1">
          {props.nodes.map((node) => {
            const target = parseNodeKey(node.key)
            const body = (
              <div className="flex items-center gap-2">
                <Badge variant={KIND_BADGE_VARIANTS[node.kind] ?? 'secondary'}>{t(`lineage.kind.${node.kind}`)}</Badge>
                <span className="truncate text-xs text-fg">{node.name !== '' ? node.name : node.key}</span>
                {node.metadata?.['problem'] !== undefined && null}
              </div>
            )
            return (
              <li key={node.key}>
                {target ? (
                  <button
                    type="button"
                    onClick={() => props.onCenter(target.kind, target.id)}
                    className="w-full rounded-md border border-transparent px-2 py-1.5 text-start hover:border-border hover:bg-surface-2"
                    title={t('lineage.centerOn')}
                  >
                    {body}
                  </button>
                ) : (
                  <div className="px-2 py-1.5">{body}</div>
                )}
              </li>
            )
          })}
        </ul>
      )}
    </div>
  )
}

/**
 * Lineage explorer (ADR-0011): pick any model, field, chart or dashboard and
 * see what it reads from, what reads it, and what breaks if it changes.
 * Clicking a node centers the graph on it.
 */
export default function LineagePage() {
  const { t } = useTranslation()
  const [kind, setKind] = useState<EntityKind>('measure')
  const [dataSourceId, setDataSourceId] = useState('')
  const [entityId, setEntityId] = useState('')

  const sources = useListDataSources()
  const sourceItems = sources.data?.status === 200 ? sources.data.data.items : []
  const activeSource = dataSourceId || sourceItems[0]?.id || ''

  const layer = useGetLatestSemanticVersion(activeSource, { query: { enabled: activeSource !== '' } })
  const published = layer.data?.status === 200 ? layer.data.data : undefined
  const charts = useListCharts({ page: 1, page_size: 200 })
  const chartItems = useMemo(
    () => (charts.data?.status === 200 ? charts.data.data.items : []),
    [charts.data],
  )
  const dashboards = useListDashboards({ page: 1, page_size: 200 })
  const dashboardItems = useMemo(
    () => (dashboards.data?.status === 200 ? dashboards.data.data.items : []),
    [dashboards.data],
  )

  // id/name candidates for the selected kind; the graph needs the id.
  const choices = useMemo<{ id: string; name: string }[]>(() => {
    switch (kind) {
      case 'semantic_model':
        return (published?.models ?? []).map((m) => ({ id: m.id, name: m.name }))
      case 'dimension':
        return (published?.dimensions ?? []).map((d) => ({
          id: d.id,
          name:
            (published?.models.find((m) => m.id === d.model_id)?.name ?? '') + '.' + d.name,
        }))
      case 'measure':
        return (published?.measures ?? []).map((m) => ({
          id: m.id,
          name:
            (published?.models.find((model) => model.id === m.model_id)?.name ?? '') + '.' + m.name,
        }))
      case 'chart':
        return chartItems.map((c) => ({ id: c.id, name: c.name }))
      case 'dashboard':
        return dashboardItems.map((d) => ({ id: d.id, name: d.name }))
    }
  }, [kind, published, chartItems, dashboardItems])

  const activeId = entityId !== '' && choices.some((c) => c.id === entityId) ? entityId : choices[0]?.id ?? ''
  const activeName = choices.find((c) => c.id === activeId)?.name ?? ''
  const graph = useGetLineageGraph(kind, activeId, { query: { enabled: activeId !== '' } })
  const data = graph.data?.status === 200 ? graph.data.data : undefined

  const center = (nextKind: LineageNodeKind, id: string) => {
    if (nextKind === 'metric') return // no metric screens yet (D1)
    if (nextKind === 'chart' || nextKind === 'dashboard' || nextKind === 'semantic_model' || nextKind === 'dimension' || nextKind === 'measure') {
      setKind(nextKind as EntityKind)
      setEntityId(id)
    }
  }

  return (
    <div className="flex flex-col gap-4" data-testid="lineage-page">
      <div className="flex flex-col gap-1">
        <h1 className="text-sm font-semibold text-fg">{t('lineage.title')}</h1>
        <p className="text-xs text-fg-muted">{t('lineage.subtitle')}</p>
      </div>

      <div className="flex flex-wrap items-end gap-3">
        <div className="flex flex-col gap-1">
          <Label htmlFor="lineage-source">{t('lineage.dataSourceLabel')}</Label>
          <Select value={activeSource} onValueChange={setDataSourceId}>
            <SelectTrigger id="lineage-source" className="w-52" aria-label={t('lineage.dataSourceLabel')}>
              <SelectValue placeholder={t('lineage.pick')} />
            </SelectTrigger>
            <SelectContent>
              {sourceItems.map((source) => (
                <SelectItem key={source.id} value={source.id}>
                  {source.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
        <div className="flex flex-col gap-1">
          <Label htmlFor="lineage-kind">{t('lineage.kindLabel')}</Label>
          <Select value={kind} onValueChange={(next) => { setKind(next as EntityKind); setEntityId('') }}>
            <SelectTrigger id="lineage-kind" className="w-44" aria-label={t('lineage.kindLabel')}>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {KINDS.map((candidate) => (
                <SelectItem key={candidate} value={candidate}>
                  {t(`lineage.kind.${candidate}`)}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
        <div className="flex flex-col gap-1">
          <Label htmlFor="lineage-entity">{t('lineage.entityLabel')}</Label>
          <Select value={activeId} onValueChange={setEntityId}>
            <SelectTrigger id="lineage-entity" className="w-64" aria-label={t('lineage.entityLabel')}>
              <SelectValue placeholder={t('lineage.pick')} />
            </SelectTrigger>
            <SelectContent>
              {choices.map((choice) => (
                <SelectItem key={choice.id} value={choice.id}>
                  {choice.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
      </div>

      {sources.isLoading || (activeId !== '' && graph.isPending) ? (
        <div className="grid gap-4 lg:grid-cols-3">
          <Skeleton className="h-48 w-full" />
          <Skeleton className="h-48 w-full" />
          <Skeleton className="h-48 w-full" />
        </div>
      ) : sourceItems.length === 0 ? (
        <EmptyState icon={GitBranch} title={t('lineage.noSourcesTitle')} description={t('lineage.noSourcesDescription')} />
      ) : choices.length === 0 ? (
        <EmptyState icon={GitBranch} title={t('lineage.noEntitiesTitle')} description={t('lineage.noEntitiesDescription')} />
      ) : graph.isError ? (
        <ErrorState title={t('lineage.loadError')} onRetry={() => void graph.refetch()} />
      ) : data === undefined ? null : (
        <div className="flex flex-col gap-4">
          <Card>
            <CardContent className="flex flex-col gap-2 p-4">
              <div className="flex items-center gap-2">
                <Badge variant="default">{t(`lineage.kind.${data.entity.kind}`)}</Badge>
                <span className="text-xs font-semibold text-fg">{data.entity.name !== '' ? data.entity.name : activeName}</span>
              </div>
              {(data.missing?.length ?? 0) > 0 && (
                <p role="alert" className="flex items-center gap-1.5 text-2xs text-warning">
                  <ShieldAlert className="size-3.5" aria-hidden />
                  {t('lineage.missingEdges', { count: data.missing?.length ?? 0 })}
                </p>
              )}
            </CardContent>
          </Card>
          <div className="grid gap-4 lg:grid-cols-3">
            <Card>
              <CardContent className="p-4">
                <NodeList
                  title={t('lineage.upstream')}
                  icon={ArrowUp}
                  nodes={data.upstream}
                  emptyKey="lineage.empty.upstream"
                  onCenter={center}
                />
              </CardContent>
            </Card>
            <Card>
              <CardContent className="p-4">
                <NodeList
                  title={t('lineage.downstream')}
                  icon={ArrowDown}
                  nodes={data.downstream}
                  emptyKey="lineage.empty.downstream"
                  onCenter={center}
                />
              </CardContent>
            </Card>
            <Card>
              <CardContent className="p-4">
                <NodeList
                  title={t('lineage.impact')}
                  icon={Zap}
                  nodes={data.impact}
                  emptyKey="lineage.empty.impact"
                  onCenter={center}
                />
              </CardContent>
            </Card>
          </div>
          <Tooltip>
            <TooltipTrigger asChild>
              <p className="flex items-center gap-1.5 text-2xs text-fg-subtle">
                <Network className="size-3.5" aria-hidden />
                {t('lineage.hint')}
              </p>
            </TooltipTrigger>
            <TooltipContent side="bottom">{t('lineage.hintDetail')}</TooltipContent>
          </Tooltip>
        </div>
      )}
    </div>
  )
}
