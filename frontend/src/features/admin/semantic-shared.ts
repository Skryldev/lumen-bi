import { ApiError } from '@/api/client'
import type {
  ModelSet,
  SemanticDimensionType,
  SemanticJoinCardinality,
  SemanticJoinPayload,
  SemanticJoinType,
  SemanticMeasureAgg,
  SemanticMeasureFormat,
  SemanticMeasurePayload,
} from '@/api/generated/model'

/**
 * Shared helpers for the semantic model studio: enum option tuples for the
 * form kit, i18n label-key maps, safe parsers for the masked payload strings,
 * the derived-measure DSL lint used by the live expression hint, and the
 * ApiError → toast mapping used by every mutation here. No components — this
 * file stays free of JSX.
 */

export const DIMENSION_TYPES = ['string', 'number', 'boolean', 'time'] as const satisfies readonly SemanticDimensionType[]

export const AGGS = ['sum', 'avg', 'min', 'max', 'count', 'count_distinct'] as const satisfies readonly SemanticMeasureAgg[]

export const MEASURE_FORMATS = ['number', 'currency', 'percent'] as const satisfies readonly SemanticMeasureFormat[]

export const JOIN_TYPES = ['left', 'inner'] as const satisfies readonly SemanticJoinType[]

export const CARDINALITIES = ['many_to_one', 'one_to_many', 'one_to_one'] as const satisfies readonly SemanticJoinCardinality[]

export const DIMENSION_TYPE_LABEL_KEYS: Record<SemanticDimensionType, string> = {
  string: 'semantic.dimString',
  number: 'semantic.dimNumber',
  boolean: 'semantic.dimBoolean',
  time: 'semantic.dimTime',
}

export const AGG_LABEL_KEYS: Record<SemanticMeasureAgg, string> = {
  sum: 'semantic.aggSum',
  avg: 'semantic.aggAvg',
  min: 'semantic.aggMin',
  max: 'semantic.aggMax',
  count: 'semantic.aggCount',
  count_distinct: 'semantic.aggCountDistinct',
}

export const MEASURE_FORMAT_LABEL_KEYS: Record<SemanticMeasureFormat, string> = {
  number: 'semantic.formatNumber',
  currency: 'semantic.formatCurrency',
  percent: 'semantic.formatPercent',
}

export const JOIN_TYPE_LABEL_KEYS: Record<SemanticJoinType, string> = {
  left: 'semantic.joinLeft',
  inner: 'semantic.joinInner',
}

export const CARDINALITY_LABEL_KEYS: Record<SemanticJoinCardinality, string> = {
  many_to_one: 'semantic.cardManyToOne',
  one_to_many: 'semantic.cardOneToMany',
  one_to_one: 'semantic.cardOneToOne',
}

/** Cardinality → Badge variant (many_to_one=info, one_to_many=default, one_to_one=secondary). */
export const CARDINALITY_BADGE_VARIANTS: Record<SemanticJoinCardinality, 'default' | 'info' | 'secondary'> = {
  many_to_one: 'info',
  one_to_many: 'default',
  one_to_one: 'secondary',
}

export const JOIN_TYPE_BADGE_VARIANTS: Record<SemanticJoinType, 'default' | 'info' | 'secondary'> = {
  left: 'secondary',
  inner: 'info',
}

/** The working set responses mask enums as plain strings — narrow safely. */

export function parseDimensionType(value: string): SemanticDimensionType | undefined {
  return (DIMENSION_TYPES as readonly string[]).includes(value) ? (value as SemanticDimensionType) : undefined
}

export function parseAgg(value: string): SemanticMeasureAgg | undefined {
  return (AGGS as readonly string[]).includes(value) ? (value as SemanticMeasureAgg) : undefined
}

export function parseMeasureFormat(value: string): SemanticMeasureFormat | undefined {
  return (MEASURE_FORMATS as readonly string[]).includes(value) ? (value as SemanticMeasureFormat) : undefined
}

export function parseJoinType(value: string): SemanticJoinType | undefined {
  return (JOIN_TYPES as readonly string[]).includes(value) ? (value as SemanticJoinType) : undefined
}

export function parseCardinality(value: string): SemanticJoinCardinality | undefined {
  return (CARDINALITIES as readonly string[]).includes(value) ? (value as SemanticJoinCardinality) : undefined
}

// ---- derived-measure DSL lint (mirrors the server grammar's surface rules) --

/** Chars the expression DSL accepts: identifiers, digits, + - * / ( ) and whitespace. */
export const EXPRESSION_ALLOWED = /^[A-Za-z0-9_+\-*/()\s]*$/

export interface ExpressionCheck {
  ok: boolean
  /** i18n key describing the current state (hint or validation message). */
  key: string
}

/**
 * Client-side lint for the derived-measure expression, driving both the live
 * hint under the textarea and the zod validation. The authoritative check is
 * the server (400 surfaces its own message inline).
 */
export function checkExpression(value: unknown): ExpressionCheck {
  const text = typeof value === 'string' ? value.trim() : ''
  if (text === '') return { ok: false, key: 'semantic.expressionHintEmpty' }
  if (text.length < 2) return { ok: false, key: 'semantic.expressionHintTooShort' }
  if (!EXPRESSION_ALLOWED.test(text)) return { ok: false, key: 'semantic.expressionHintBadChars' }
  return { ok: true, key: 'semantic.expressionHintOk' }
}

// ---- presentation helpers ---------------------------------------------------

/** "Order Items / سفارش‌ها" from the optional bilingual labels; "—" when empty. */
export function formatBilingualLabel(labelEn: string | undefined, labelFa: string | undefined): string {
  const parts = [labelEn?.trim(), labelFa?.trim()].filter((part): part is string => Boolean(part))
  return parts.length > 0 ? parts.join(' / ') : '—'
}

/** "orders (order_id → id)" for a join row / delete dialog. */
export function formatJoinTarget(join: SemanticJoinPayload, toModelName: string): string {
  return `${toModelName} (${join.from_column} → ${join.to_column})`
}

export interface DraftSummary {
  models: number
  dimensions: number
  measures: number
  joins: number
}

/** Counts for the "5 models, 29 dimensions, …" toast after draft generation. */
export function summarizeModelSet(set: ModelSet): DraftSummary {
  return {
    models: set.models.length,
    dimensions: set.dimensions.length,
    measures: set.measures.length,
    joins: set.joins.length,
  }
}

// ---- error mapping ----------------------------------------------------------

/**
 * Toast text for a failed semantic action, per the API's guardrail codes:
 * 401 → session-expired, 403 → forbidden, validation_failed → the server's
 * own message (e.g. a DSL error); anything else falls back to the caller's
 * i18n key. 409 is deliberately NOT mapped here — duplicate model names are
 * surfaced inline in the edit dialog instead of a toast.
 */
export function describeSemanticError(error: unknown, t: (key: string) => string, fallbackKey: string): string {
  if (error instanceof ApiError) {
    if (error.code === 'unauthorized' || error.status === 401) return t('semantic.errorSessionExpired')
    if (error.code === 'forbidden' || error.status === 403) return t('semantic.errorForbidden')
    if (error.code === 'validation_failed') return error.message
  }
  return t(fallbackKey)
}

// ---- delete confirmations ----------------------------------------------------

/** One delete confirmation target, spanning models/dimensions/measures/joins. */
export type SemanticDeleteKind = 'model' | 'dimension' | 'measure' | 'join'

export interface SemanticDeleteTarget {
  kind: SemanticDeleteKind
  id: string
  /** Display name for the confirmation copy. */
  name: string
}

export const DELETE_TITLE_KEYS: Record<SemanticDeleteKind, string> = {
  model: 'semantic.deleteModelTitle',
  dimension: 'semantic.deleteDimensionTitle',
  measure: 'semantic.deleteMeasureTitle',
  join: 'semantic.deleteJoinTitle',
}

export const DELETE_FOR_KEYS: Record<SemanticDeleteKind, string> = {
  model: 'semantic.deleteModelFor',
  dimension: 'semantic.deleteDimensionFor',
  measure: 'semantic.deleteMeasureFor',
  join: 'semantic.deleteJoinFor',
}

export const DELETED_TOAST_KEYS: Record<SemanticDeleteKind, string> = {
  model: 'semantic.modelDeletedToast',
  dimension: 'semantic.dimensionDeletedToast',
  measure: 'semantic.measureDeletedToast',
  join: 'semantic.joinDeletedToast',
}

/** Kinds a create-or-edit dialog can save (join has create only, model edit only). */
export type SemanticSavedKind = 'model' | 'dimension' | 'measure' | 'join'

export const CREATED_TOAST_KEYS: Record<SemanticSavedKind, string> = {
  model: 'semantic.modelUpdatedToast',
  dimension: 'semantic.dimensionCreatedToast',
  measure: 'semantic.measureCreatedToast',
  join: 'semantic.joinCreatedToast',
}

export const UPDATED_TOAST_KEYS: Record<SemanticSavedKind, string> = {
  model: 'semantic.modelUpdatedToast',
  dimension: 'semantic.dimensionUpdatedToast',
  measure: 'semantic.measureUpdatedToast',
  join: 'semantic.joinCreatedToast',
}

/** Badge content: a translatable key when the payload value is a known enum, else the raw server string. */
export type SemanticBadge =
  | { kind: 'key'; key: string; variant: 'default' | 'info' | 'warning' | 'secondary' }
  | { kind: 'raw'; text: string; variant: 'default' | 'info' | 'warning' | 'secondary' }

/** Mode/aggregation badge for a measure row ("Derived" warning / agg info). */
export function measureModeBadge(measure: SemanticMeasurePayload): SemanticBadge {
  if (measure.derived !== undefined && measure.derived.trim() !== '') {
    return { kind: 'key', key: 'semantic.modeDerived', variant: 'warning' }
  }
  const agg = measure.agg !== undefined ? parseAgg(measure.agg) : undefined
  if (agg) return { kind: 'key', key: AGG_LABEL_KEYS[agg], variant: 'info' }
  return { kind: 'raw', text: measure.agg ?? '', variant: 'info' }
}

/** Type badge for a dimension row (known type → label key, else the raw string). */
export function dimensionTypeBadge(dimensionType: string): SemanticBadge {
  const type = parseDimensionType(dimensionType)
  if (type) return { kind: 'key', key: DIMENSION_TYPE_LABEL_KEYS[type], variant: 'secondary' }
  return { kind: 'raw', text: dimensionType, variant: 'secondary' }
}

/** Join-type badge for a join row. */
export function joinTypeBadge(join: SemanticJoinPayload): SemanticBadge {
  const type = parseJoinType(join.type)
  if (type) return { kind: 'key', key: JOIN_TYPE_LABEL_KEYS[type], variant: JOIN_TYPE_BADGE_VARIANTS[type] }
  return { kind: 'raw', text: join.type, variant: 'secondary' }
}

/** Cardinality badge for a join row. */
export function joinCardinalityBadge(join: SemanticJoinPayload): SemanticBadge {
  const cardinality = parseCardinality(join.cardinality)
  if (cardinality) {
    return { kind: 'key', key: CARDINALITY_LABEL_KEYS[cardinality], variant: CARDINALITY_BADGE_VARIANTS[cardinality] }
  }
  return { kind: 'raw', text: join.cardinality, variant: 'secondary' }
}
