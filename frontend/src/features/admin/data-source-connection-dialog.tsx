import { useMutation } from '@tanstack/react-query'
import { CircleCheck, CircleX, Loader2, Plug, TriangleAlert } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { z } from 'zod'
import { useFormContext } from 'react-hook-form'
import type { UseFormReturn } from 'react-hook-form'
import { createDataSource, testDataSourceConnection, updateDataSource } from '@/api/generated/data-sources/data-sources'
import type {
  ConnectionTestResult,
  DataSource,
  DataSourceConfig,
  DataSourceConfigProperty,
  DataSourceConfigSslMode,
} from '@/api/generated/model'
import { Form, Field, TextField, useFormStatus } from '@/components/forms/form'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { formatNumber } from '@/lib/format/numbers'
import { nameSchema } from '@/lib/validation'
import { describeDatasourceError, parseSslMode, SSL_MODES, SSL_MODE_LABEL_KEYS } from './data-source-shared'

/**
 * Create/edit connection dialog (shared). Password is write-only: it is
 * never prefilled in edit mode and an empty password saves a name-only
 * patch (the backend replaces credentials whenever a config is sent).
 * "Test connection" posts the bare form config to /datasources/test and
 * renders the outcome inline — latency/version (ok) or the driver error.
 */

const createConnectionSchema = z.object({
  name: nameSchema,
  host: z.string().min(1, 'validation.required'),
  port: z
    .string()
    .min(1, 'validation.required')
    .regex(/^\d+$/, 'validation.portInvalid')
    .refine((value) => Number(value) >= 1 && Number(value) <= 65535, 'validation.portRange'),
  database: z.string().min(1, 'validation.required'),
  user: z.string().min(1, 'validation.required'),
  password: z.string().min(1, 'validation.required'),
  ssl_mode: z.enum(SSL_MODES),
})

// Edit mode: empty password means "keep the stored credentials".
const editConnectionSchema = createConnectionSchema.extend({
  password: z.string(),
})

type ConnectionFormValues = z.infer<typeof createConnectionSchema>

type TestOutcome = { kind: 'ok' | 'failed'; result: ConnectionTestResult }

export interface DataSourceConnectionDialogProps {
  mode: 'create' | 'edit'
  /** Present only in edit mode; supplies masked config + write-only password rules. */
  source: DataSource | null
  onClose: () => void
  onSaved: (saved: DataSource) => void
}

export function DataSourceConnectionDialog({ mode, source, onClose, onSaved }: DataSourceConnectionDialogProps) {
  const { t } = useTranslation()
  const editMode = mode === 'edit' && source !== null

  const createMutation = useMutation({
    mutationFn: (input: { name: string; config: DataSourceConfig }) => createDataSource(input),
    onSuccess: (res) => {
      if (res.status === 201) onSaved(res.data)
    },
    onError: (error) => {
      toast.error(describeDatasourceError(error, t, 'datasources.errorSave'))
    },
  })

  const updateMutation = useMutation({
    mutationFn: (input: { id: string; patch: { name: string; config?: DataSourceConfig } }) =>
      updateDataSource(input.id, input.patch),
    onSuccess: (res) => {
      if (res.status === 200) onSaved(res.data)
    },
    onError: (error) => {
      toast.error(describeDatasourceError(error, t, 'datasources.errorSave'))
    },
  })

  const saving = createMutation.isPending || updateMutation.isPending

  const buildConfig = (values: ConnectionFormValues): DataSourceConfig => ({
    host: values.host,
    port: Number(values.port),
    database: values.database,
    user: values.user,
    password: values.password,
    ssl_mode: values.ssl_mode,
  })

  const handleSubmit = (values: ConnectionFormValues) => {
    if (editMode && source) {
      const patch: { name: string; config?: DataSourceConfig } = { name: values.name }
      // No config ⇒ the backend keeps the stored credentials untouched.
      if (values.password !== '') patch.config = buildConfig(values)
      updateMutation.mutate({ id: source.id, patch })
    } else {
      createMutation.mutate({ name: values.name, config: buildConfig(values) })
    }
  }

  const defaultValues: ConnectionFormValues = editMode
    ? {
        name: source.name,
        host: source.config.host,
        port: String(source.config.port),
        database: source.config.database,
        user: source.config.user,
        password: '',
        ssl_mode: parseSslMode(source.config.ssl_mode),
      }
    : { name: '', host: '', port: '5432', database: '', user: '', password: '', ssl_mode: 'prefer' }

  return (
    <Dialog
      open
      onOpenChange={(next) => {
        if (!next) onClose()
      }}
    >
      <DialogContent aria-describedby="ds-connection-desc" className="max-w-md">
        <DialogHeader>
          <DialogTitle>{t(editMode ? 'datasources.editTitle' : 'datasources.createTitle')}</DialogTitle>
          <DialogDescription id="ds-connection-desc">{t('datasources.formDescription')}</DialogDescription>
        </DialogHeader>
        <Form
          schema={editMode ? editConnectionSchema : createConnectionSchema}
          defaultValues={defaultValues}
          onSubmit={handleSubmit}
          className="flex flex-col gap-3"
        >
          <TextField name="name" label={t('datasources.name')} />
          <div className="grid grid-cols-[1fr_7rem] gap-3">
            <TextField name="host" label={t('datasources.formHost')} />
            <TextField name="port" type="number" label={t('datasources.formPort')} />
          </div>
          <TextField name="database" label={t('datasources.formDatabase')} />
          <div className="grid grid-cols-2 gap-3">
            <TextField name="user" label={t('datasources.formUser')} />
            <SslModeField />
          </div>
          <TextField
            name="password"
            type="password"
            label={t('datasources.formPassword')}
            {...(editMode ? { placeholder: t('datasources.passwordKeepPlaceholder') } : {})}
            {...(editMode ? { hint: t('datasources.passwordKeepHint') } : {})}
          />
          {editMode && source && <PasswordKeepWarning original={source.config} />}
          <TestConnectionSection editMode={editMode} saving={saving} />
          <DialogFooter>
            <Button variant="outline" onClick={onClose}>
              {t('common.cancel')}
            </Button>
            <SaveButton label={t('common.save')} pending={saving} />
          </DialogFooter>
        </Form>
      </DialogContent>
    </Dialog>
  )
}

function SslModeField() {
  const { t } = useTranslation()
  return (
    <Field name="ssl_mode" label={t('datasources.formSslMode')}>
      {({ id, value, onChange, invalid, describedBy }) => (
        <Select
          value={typeof value === 'string' && value !== '' ? (value as DataSourceConfigSslMode) : undefined}
          onValueChange={(next) => onChange(next)}
        >
          <SelectTrigger id={id} aria-invalid={invalid} aria-describedby={describedBy}>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {SSL_MODES.map((mode) => (
              <SelectItem key={mode} value={mode}>
                {t(SSL_MODE_LABEL_KEYS[mode])}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      )}
    </Field>
  )
}

/** Warns when connection fields changed but the password was left empty (edit mode). */
function PasswordKeepWarning({ original }: { original: DataSourceConfigProperty }) {
  const { t } = useTranslation()
  const form = useFormContext<Record<string, unknown>>()
  const host = form.watch('host')
  const port = form.watch('port')
  const database = form.watch('database')
  const user = form.watch('user')
  const sslMode = form.watch('ssl_mode')
  const password = form.watch('password')

  const configChanged =
    host !== original.host ||
    (typeof port === 'string' && Number(port) !== original.port) ||
    database !== original.database ||
    user !== original.user ||
    sslMode !== parseSslMode(original.ssl_mode)

  if (password === '' && configChanged) {
    return (
      <p role="status" className="flex items-center gap-1.5 text-2xs text-warning">
        <TriangleAlert aria-hidden className="size-3.5" />
        {t('datasources.passwordChangeHint')}
      </p>
    )
  }
  return null
}

/** Inline test button + outcome; lives inside the Form for field access. */
function TestConnectionSection({ editMode, saving }: { editMode: boolean; saving: boolean }) {
  const { t } = useTranslation()
  const form = useFormContext<Record<string, unknown>>()
  const [outcome, setOutcome] = useState<TestOutcome | null>(null)

  const testMutation = useMutation({
    mutationFn: (config: DataSourceConfig) => testDataSourceConnection(config),
    onSuccess: (res) => {
      if (res.status === 200) {
        setOutcome(res.data.ok ? { kind: 'ok', result: res.data } : { kind: 'failed', result: res.data })
      }
    },
    onError: (error) => {
      toast.error(describeDatasourceError(error, t, 'datasources.errorTest'))
    },
  })

  const password = form.watch('password')
  const passwordEmpty = typeof password !== 'string' || password === ''
  // The test endpoint needs the bare config; in edit mode an empty password
  // cannot reach the stored credentials, so testing is disabled until filled.
  const testDisabled = testMutation.isPending || saving || (editMode && passwordEmpty)

  const runTest = () => {
    void form.trigger().then((valid) => {
      if (!valid) return
      const config: DataSourceConfig = {
        host: readString(form, 'host'),
        port: Number(readString(form, 'port')),
        database: readString(form, 'database'),
        user: readString(form, 'user'),
        password: readString(form, 'password'),
        ssl_mode: parseSslMode(readString(form, 'ssl_mode')),
      }
      setOutcome(null)
      testMutation.mutate(config)
    })
  }

  return (
    <div className="flex flex-col gap-2">
      <Button variant="outline" disabled={testDisabled} onClick={runTest}>
        {testMutation.isPending ? <Loader2 className="animate-spin" aria-hidden /> : <Plug aria-hidden />}
        {testMutation.isPending ? t('datasources.testing') : t('datasources.testConnection')}
      </Button>
      {testMutation.isPending && (
        <p role="status" className="flex items-center gap-2 text-2xs text-fg-muted">
          <Loader2 className="size-3.5 animate-spin" aria-hidden /> {t('datasources.testing')}
        </p>
      )}
      {outcome && outcome.kind === 'ok' && (
        <div
          role="status"
          className="flex flex-col gap-1 rounded-md border border-success/30 bg-success-subtle px-3 py-2 text-2xs text-success"
        >
          <span className="flex items-center gap-1.5 font-medium">
            <CircleCheck aria-hidden className="size-3.5" /> {t('datasources.testOk')}
          </span>
          <span>{t('datasources.testLatencyMs', { ms: formatNumber(outcome.result.latency_ms ?? 0) })}</span>
          {outcome.result.version && <span>{t('datasources.testVersion')}: {outcome.result.version}</span>}
        </div>
      )}
      {outcome && outcome.kind === 'failed' && (
        <div
          role="alert"
          className="flex flex-col gap-1 rounded-md border border-danger/30 bg-danger-subtle px-3 py-2 text-2xs text-danger"
        >
          <span className="flex items-center gap-1.5 font-medium">
            <CircleX aria-hidden className="size-3.5" /> {t('datasources.testFailed')}
          </span>
          {outcome.result.error && <span>{outcome.result.error}</span>}
        </div>
      )}
      {outcome && outcome.result.warnings && outcome.result.warnings.length > 0 && (
        <div
          role="status"
          className="flex flex-col gap-1 rounded-md border border-warning/30 bg-warning-subtle px-3 py-2 text-2xs text-warning"
        >
          <span className="flex items-center gap-1.5 font-medium">
            <TriangleAlert aria-hidden className="size-3.5" /> {t('datasources.testWarnings')}
          </span>
          <ul className="list-disc ps-4">
            {outcome.result.warnings.map((warning) => (
              <li key={warning}>{warning}</li>
            ))}
          </ul>
        </div>
      )}
    </div>
  )
}

function SaveButton({ label, pending }: { label: string; pending: boolean }) {
  const { isSubmitting } = useFormStatus()
  const disabled = isSubmitting || pending
  return (
    <Button type="submit" disabled={disabled}>
      {disabled && <Loader2 className="animate-spin" aria-hidden />}
      {label}
    </Button>
  )
}

/** Form values are validated before use; this just narrows the untyped store. */
function readString(form: UseFormReturn<Record<string, unknown>>, key: string): string {
  const raw: unknown = form.getValues(key)
  return typeof raw === 'string' ? raw : ''
}
