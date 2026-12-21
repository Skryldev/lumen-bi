import { ApiError } from '@/api/client'
import { DataSourceConfigSslMode } from '@/api/generated/model'
import type {
  DataSourceConfigProperty,
  DataSourceStatus,
  ForeignKeyDef,
  SnapshotDiff,
} from '@/api/generated/model'
import { formatNumber } from '@/lib/format/numbers'

/**
 * Shared helpers for the data sources admin screens: status/ssl presentation
 * maps, masked-config formatting, diff emptiness and the ApiError → toast
 * message mapping used by every mutation here. No components — this file
 * stays free of JSX.
 */

/** Status → Badge variant (untested=secondary, ok=success, error=danger). */
export const STATUS_BADGE_VARIANTS: Record<DataSourceStatus, 'secondary' | 'success' | 'danger'> = {
  untested: 'secondary',
  ok: 'success',
  error: 'danger',
}

export const STATUS_LABEL_KEYS: Record<DataSourceStatus, string> = {
  untested: 'datasources.statusUntested',
  ok: 'datasources.statusOk',
  error: 'datasources.statusError',
}

export const SSL_MODES = ['disable', 'prefer', 'require'] as const satisfies readonly DataSourceConfigSslMode[]

export const SSL_MODE_LABEL_KEYS: Record<DataSourceConfigSslMode, string> = {
  disable: 'datasources.sslDisable',
  prefer: 'datasources.sslPrefer',
  require: 'datasources.sslRequire',
}

/** The masked response config types ssl_mode as string — narrow safely. */
export function parseSslMode(value: string | undefined): DataSourceConfigSslMode {
  return value === 'disable' || value === 'prefer' || value === 'require' ? value : 'prefer'
}

/** "host:port/database" from the masked response config (never a password). */
export function formatConfigTarget(config: DataSourceConfigProperty): string {
  return `${config.host}:${formatNumber(config.port)}/${config.database}`
}

/** FK summary cell text, e.g. "→ orders (order_id)". */
export function formatForeignKey(fk: ForeignKeyDef): string {
  return `→ ${fk.to_table} (${fk.from_columns.join(', ')})`
}

export function isDiffEmpty(diff: SnapshotDiff): boolean {
  return (
    diff.added_tables.length === 0 &&
    diff.removed_tables.length === 0 &&
    diff.added_columns.length === 0 &&
    diff.removed_columns.length === 0 &&
    diff.type_changes.length === 0
  )
}

/**
 * Toast text for a failed data source action, per the API's guardrail codes:
 * 401 → session-expired, 403 → forbidden, validation_failed → the server's
 * own validation message; anything else falls back to the caller's i18n key.
 */
export function describeDatasourceError(
  error: unknown,
  t: (key: string) => string,
  fallbackKey: string,
): string {
  if (error instanceof ApiError) {
    if (error.code === 'unauthorized' || error.status === 401) return t('datasources.errorSessionExpired')
    if (error.code === 'forbidden' || error.status === 403) return t('datasources.errorForbidden')
    if (error.code === 'validation_failed') return error.message
  }
  return t(fallbackKey)
}
