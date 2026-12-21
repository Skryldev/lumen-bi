import { X } from 'lucide-react'
import { useId } from 'react'
import { useTranslation } from 'react-i18next'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Button } from '@/components/ui/button'
import type { CrossFilterChip } from './cross-filter-store'
import type { GlobalFilters } from './dashboard-shared'

/**
 * Global filter bar shared by the dashboard view and the public viewer:
 * date-range inputs (when any card has a time dimension), one combo input per
 * unique dimension across card specs, and the removable cross-filter chips.
 */
export function GlobalFilterBar({
  dimensionNames,
  dimensionOptions,
  filters,
  onChange,
  dateSupported,
  chips,
  onRemoveChip,
  onClearChips,
}: {
  dimensionNames: string[]
  dimensionOptions: Record<string, string[]>
  filters: GlobalFilters
  onChange: (next: GlobalFilters) => void
  dateSupported: boolean
  chips: CrossFilterChip[]
  onRemoveChip: (field: string) => void
  onClearChips: () => void
}) {
  const { t } = useTranslation()
  const fromId = useId()
  const toId = useId()

  const setDate = (part: 'from' | 'to', value: string) => {
    onChange({ ...filters, dateRange: { ...filters.dateRange, [part]: value } })
  }
  const setDimension = (field: string, value: string) => {
    onChange({ ...filters, dimensionValues: { ...filters.dimensionValues, [field]: value } })
  }
  const hasActive =
    (filters.dateRange.from !== '' || filters.dateRange.to !== '') ||
    Object.values(filters.dimensionValues).some((value) => value.trim() !== '')

  return (
    <div className="flex flex-col gap-2 rounded-lg border border-border bg-surface px-3 py-2">
      <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
        <span className="text-2xs font-semibold uppercase tracking-wide text-fg-subtle">
          {t('dashboards.filterTitle')}
        </span>
        <div className="flex items-center gap-2">
          <div className="flex flex-col gap-0.5">
            <Label htmlFor={fromId} className="text-2xs text-fg-muted">
              {t('dashboards.dateFrom')}
            </Label>
            <Input
              id={fromId}
              type="date"
              value={filters.dateRange.from}
              onChange={(event) => setDate('from', event.target.value)}
              disabled={!dateSupported}
              className="h-7 w-36 text-2xs"
              aria-disabled={!dateSupported}
            />
          </div>
          <div className="flex flex-col gap-0.5">
            <Label htmlFor={toId} className="text-2xs text-fg-muted">
              {t('dashboards.dateTo')}
            </Label>
            <Input
              id={toId}
              type="date"
              value={filters.dateRange.to}
              onChange={(event) => setDate('to', event.target.value)}
              disabled={!dateSupported}
              className="h-7 w-36 text-2xs"
              aria-disabled={!dateSupported}
            />
          </div>
          {!dateSupported && (
            <span className="max-w-48 text-2xs text-fg-subtle" dir="auto">
              {t('public.dateRangeUnsupported')}
            </span>
          )}
        </div>
        {dimensionNames.map((field) => (
          <DimensionFilterInput
            key={field}
            field={field}
            value={filters.dimensionValues[field] ?? ''}
            options={dimensionOptions[field] ?? []}
            onChange={(value) => setDimension(field, value)}
          />
        ))}
        {dimensionNames.length === 0 && (
          <span className="text-2xs text-fg-subtle">{t('dashboards.noDimensionFilters')}</span>
        )}
        {hasActive && (
          <Button
            size="sm"
            variant="ghost"
            className="ms-auto h-7 text-2xs"
            onClick={() =>
              onChange({ dateRange: { from: '', to: '' }, dimensionValues: {} })
            }
          >
            {t('dashboards.clearFilters')}
          </Button>
        )}
      </div>
      {chips.length > 0 && (
        <div className="flex flex-wrap items-center gap-1.5 border-t border-border pt-2">
          <span className="text-2xs font-semibold uppercase tracking-wide text-fg-subtle">
            {t('dashboards.crossFilterLabel')}
          </span>
          {chips.map((chip) => (
            <span
              key={chip.field}
              className="inline-flex max-w-72 items-center gap-1 rounded-full bg-primary-subtle px-2 py-0.5 font-mono text-2xs text-primary"
            >
              <span className="truncate" dir="auto">
                {chip.field} = {chip.value}
              </span>
              <button
                type="button"
                className="rounded-full p-0.5 hover:text-danger"
                aria-label={t('dashboards.removeChip')}
                onClick={() => onRemoveChip(chip.field)}
              >
                <X className="size-3" aria-hidden />
              </button>
            </span>
          ))}
          <Button size="sm" variant="ghost" className="h-6 text-2xs" onClick={onClearChips}>
            {t('dashboards.clearAllChips')}
          </Button>
        </div>
      )}
    </div>
  )
}

/** One dimension combo: free-text input with known values as datalist options. */
function DimensionFilterInput({
  field,
  value,
  options,
  onChange,
}: {
  field: string
  value: string
  options: string[]
  onChange: (value: string) => void
}) {
  const { t } = useTranslation()
  const listId = useId()
  return (
    <div className="flex flex-col gap-0.5">
      <label htmlFor={`dim-${listId}`} className="text-2xs text-fg-muted">
        {t('dashboards.dimensionFilter', { field })}
      </label>
      <Input
        id={`dim-${listId}`}
        list={`opts-${listId}`}
        value={value}
        onChange={(event) => onChange(event.target.value)}
        placeholder={t('dashboards.dimensionFilterPlaceholder')}
        aria-label={t('dashboards.dimensionFilter', { field })}
        className="h-7 w-40 font-mono text-2xs"
        dir="auto"
      />
      <datalist id={`opts-${listId}`}>
        {options.map((option) => (
          <option key={option} value={option} />
        ))}
      </datalist>
    </div>
  )
}
