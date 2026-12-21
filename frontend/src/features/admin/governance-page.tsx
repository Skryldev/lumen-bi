import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Eye, Lock, Pencil, Plus, ShieldAlert, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { z } from 'zod'
import { ApiError } from '@/api/client'
import {
  createDataPolicy,
  deleteDataPolicy,
  getListDataPoliciesQueryKey,
  updateDataPolicy,
  useGetEffectivePolicies,
  useListDataPolicies,
} from '@/api/generated/governance/governance'
import { useListDataSources } from '@/api/generated/data-sources/data-sources'
import { useListUsers } from '@/api/generated/users/users'
import type { CreateDataPolicyRequest, DataPolicy, DataPolicyStatus, User } from '@/api/generated/model'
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
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Skeleton } from '@/components/ui/skeleton'
import { Switch } from '@/components/ui/switch'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { Field, Form, TextField, useFormStatus } from '@/components/forms/form'
import { useSession } from '@/features/auth/session'
import { formatDate } from '@/lib/format/dates'

const ROW_OPS = ['eq', 'neq', 'in', 'lt', 'lte', 'gt', 'gte', 'between'] as const

type RowOp = (typeof ROW_OPS)[number]

const policySchema = z.object({
  name: z.string().trim().min(1).max(120),
  kind: z.enum(['row', 'column']),
  // '' = everyone of the role below; editor/viewer restrict by role.
  role: z.enum(['', 'editor', 'viewer']),
  // '' = everyone the role covers; a uuid pins one user.
  userId: z.string(),
  // Row rule.
  field: z.string(),
  op: z.enum(ROW_OPS),
  valueFrom: z.string(),
  valueTo: z.string(),
  // Column policy: one canonical key per line.
  hiddenText: z.string(),
  enabled: z.boolean(),
})

export type PolicyFormValues = {
  name: string
  kind: 'row' | 'column'
  role: '' | 'editor' | 'viewer'
  userId: string
  field: string
  op: RowOp
  valueFrom: string
  valueTo: string
  hiddenText: string
  enabled: boolean
}

const STATUS_VARIANTS: Record<DataPolicyStatus, 'success' | 'danger' | 'secondary'> = {
  ok: 'success',
  broken: 'danger',
  unchecked: 'secondary',
}

const OP_LABEL_KEYS: Record<RowOp, string> = {
  eq: 'governance.op.eq',
  neq: 'governance.op.neq',
  in: 'governance.op.in',
  lt: 'governance.op.lt',
  lte: 'governance.op.lte',
  gt: 'governance.op.gt',
  gte: 'governance.op.gte',
  between: 'governance.op.between',
}

/** Numbers travel as JSON numbers, exactly as the planner tests them. */
export function parseScalar(raw: string): string | number {
  const trimmed = raw.trim()
  return /^-?\d+(\.\d+)?$/.test(trimmed) ? Number(trimmed) : trimmed
}

/** The row rule's bound value, per the operator's shape. */
export function rowValue(values: PolicyFormValues): unknown {
  if (values.op === 'in') {
    return values.valueFrom
      .split(',')
      .map((item) => parseScalar(item))
      .filter((item) => item !== '')
  }
  if (values.op === 'between') {
    return [parseScalar(values.valueFrom), parseScalar(values.valueTo)]
  }
  return parseScalar(values.valueFrom)
}

/** The column policy's hidden keys, one per line. */
export function hiddenKeys(values: PolicyFormValues): string[] {
  return values.hiddenText
    .split('\n')
    .map((key) => key.trim())
    .filter((key) => key !== '')
}

export function buildRequest(values: PolicyFormValues): CreateDataPolicyRequest {
  const request: CreateDataPolicyRequest = {
    name: values.name.trim(),
    kind: values.kind,
    enabled: values.enabled,
  }
  if (values.userId) {
    request.user_id = values.userId
  } else if (values.role) {
    request.role = values.role
  }
  if (values.kind === 'row') {
    request.field = values.field.trim()
    request.op = values.op
    request.value = rowValue(values)
  } else {
    request.hidden = hiddenKeys(values)
  }
  return request
}

/** Toast/inline text for a refused policy, per the API's codes. */
function describePolicyError(error: unknown, t: (key: string) => string): string {
  if (error instanceof ApiError) {
    if (error.code === 'INVALID_SPEC') return error.message
    if (error.status === 400) return error.message
    if (error.status === 404) return t('governance.errorNotFound')
  }
  return t('governance.errorSave')
}

function SubmitButton({ label }: { label: string }) {
  const { isSubmitting } = useFormStatus()
  return (
    <Button type="submit" disabled={isSubmitting}>
      {label}
    </Button>
  )
}

/** Applies-to text: "everyone (except admins)" / "editor" / "viewer" / the user's name. */
function appliesToLabel(
  policy: Pick<DataPolicy, 'role' | 'user_id'>,
  t: (key: string) => string,
  userName?: string,
): string {
  if (policy.user_id) return userName ?? policy.user_id
  if (policy.role) return t(`governance.role.${policy.role}`)
  return t('governance.appliesToEveryone')
}

function ruleLabel(policy: DataPolicy, t: (key: string) => string): string {
  if (policy.kind === 'row') {
    const value =
      Array.isArray(policy.value) ? (policy.value as unknown[]).map((item) => String(item)).join(', ') : String(policy.value ?? '')
    return `${policy.field} ${t(OP_LABEL_KEYS[(policy.op ?? 'eq') as RowOp]).toLowerCase()} ${value}`
  }
  return (policy.hidden ?? []).join(', ')
}

// ---- policy dialog -----------------------------------------------------------

type DialogState = { mode: 'create' } | { mode: 'edit'; policy: DataPolicy }

function PolicyDialog(props: {
  state: DialogState
  onClose: () => void
  dataSourceId: string
  users: User[]
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [formError, setFormError] = useState<string | null>(null)
  const editing = props.state.mode === 'edit' ? props.state.policy : undefined
  const [kind, setKind] = useState<'row' | 'column'>(editing?.kind ?? 'row')
  const [op, setOp] = useState<RowOp>((editing?.op as RowOp | undefined) ?? 'eq')
  const [appliesTo, setAppliesTo] = useState<'all' | 'role' | 'user'>(
    editing?.user_id ? 'user' : editing?.role ? 'role' : 'all',
  )

  const invalidate = () => {
    void queryClient.invalidateQueries({ queryKey: getListDataPoliciesQueryKey(props.dataSourceId) })
  }

  const submit = async (raw: Record<string, unknown>) => {
    setFormError(null)
    const values = raw as unknown as PolicyFormValues
    const name = values.name.trim()
    try {
      if (editing) {
        // PATCH: only the fields of this policy's kind. An empty role/user
        // clears the selector (the API treats '' as "everyone of the role").
        await updateDataPolicy(editing.id, {
          name,
          role: values.userId ? '' : values.role,
          user_id: values.userId,
          ...(values.kind === 'row'
            ? { field: values.field.trim(), op: values.op, value: rowValue(values) }
            : { hidden: hiddenKeys(values) }),
          enabled: values.enabled,
        })
        toast.success(t('governance.updatedToast', { name }))
      } else {
        await createDataPolicy(props.dataSourceId, buildRequest(values))
        toast.success(t('governance.createdToast', { name }))
      }
      invalidate()
      props.onClose()
    } catch (error) {
      setFormError(describePolicyError(error, t))
    }
  }

  const defaultValues: PolicyFormValues = {
    name: editing?.name ?? '',
    kind: editing?.kind ?? 'row',
    role: (editing?.role as PolicyFormValues['role']) ?? '',
    userId: editing?.user_id ?? '',
    field: editing?.field ?? '',
    op: (editing?.op as RowOp | undefined) ?? 'eq',
    valueFrom:
      editing?.value === undefined
        ? ''
        : Array.isArray(editing.value)
          ? op === 'between'
            ? String(editing.value[0] ?? '')
            : (editing.value as unknown[]).map((item) => String(item)).join(', ')
          : String(editing.value),
    valueTo: op === 'between' && Array.isArray(editing?.value) ? String(editing.value[1] ?? '') : '',
    hiddenText: (editing?.hidden ?? []).join('\n'),
    enabled: editing?.enabled ?? true,
  }

  return (
    <Dialog open onOpenChange={(open) => !open && props.onClose()}>
      <DialogContent className="max-w-lg">
        <DialogHeader>
          <DialogTitle>{editing ? t('governance.editTitle') : t('governance.createTitle')}</DialogTitle>
          <DialogDescription>{t('governance.dialogDescription')}</DialogDescription>
        </DialogHeader>
        <Form schema={policySchema} defaultValues={defaultValues} onSubmit={submit}>
          <div className="flex flex-col gap-3">
            <TextField name="name" label={t('governance.nameLabel')} />
            <div className="grid grid-cols-2 gap-3">
              {!editing && (
                <Field name="kind" label={t('governance.kindLabel')}>
                  {({ id, value, onChange }) => (
                    <Select
                      value={value as string}
                      onValueChange={(next) => {
                        onChange(next)
                        setKind(next as 'row' | 'column')
                      }}
                    >
                      <SelectTrigger id={id} aria-label={t('governance.kindLabel')}>
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value="row">{t('governance.kind.row')}</SelectItem>
                        <SelectItem value="column">{t('governance.kind.column')}</SelectItem>
                      </SelectContent>
                    </Select>
                  )}
                </Field>
              )}
              <Field name="appliesTo" label={t('governance.appliesToLabel')}>
                {() => (
                  <Select
                    value={appliesTo}
                    onValueChange={(next) => setAppliesTo(next as typeof appliesTo)}
                  >
                    <SelectTrigger aria-label={t('governance.appliesToLabel')}>
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="all">{t('governance.appliesToEveryone')}</SelectItem>
                      <SelectItem value="role">{t('governance.appliesToRole')}</SelectItem>
                      <SelectItem value="user">{t('governance.appliesToUser')}</SelectItem>
                    </SelectContent>
                  </Select>
                )}
              </Field>
              {appliesTo === 'role' && (
                <Field name="role" label={t('governance.roleLabel')}>
                  {({ value, onChange }) => (
                    <Select value={value === '' ? undefined : (value as string)} onValueChange={(next) => onChange(next)}>
                      <SelectTrigger aria-label={t('governance.roleLabel')}>
                        <SelectValue placeholder={t('governance.rolePlaceholder')} />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value="editor">{t('governance.role.editor')}</SelectItem>
                        <SelectItem value="viewer">{t('governance.role.viewer')}</SelectItem>
                      </SelectContent>
                    </Select>
                  )}
                </Field>
              )}
              {appliesTo === 'user' && (
                <Field name="userId" label={t('governance.userLabel')}>
                  {({ value, onChange }) => (
                    <Select value={value === '' ? undefined : (value as string)} onValueChange={(next) => onChange(next)}>
                      <SelectTrigger aria-label={t('governance.userLabel')}>
                        <SelectValue placeholder={t('governance.userPlaceholder')} />
                      </SelectTrigger>
                      <SelectContent>
                        {props.users.map((user) => (
                          <SelectItem key={user.id} value={user.id}>
                            {user.name} ({user.email})
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                  )}
                </Field>
              )}
            </div>

            {kind === 'row' ? (
              <>
                <TextField
                  name="field"
                  label={t('governance.fieldLabel')}
                  hint={t('governance.fieldHint')}
                  placeholder="orders.status"
                />
                <Field name="op" label={t('governance.opLabel')}>
                  {({ id, value, onChange }) => (
                    <Select
                      value={value as string}
                      onValueChange={(next) => {
                        onChange(next)
                        setOp(next as RowOp)
                      }}
                    >
                      <SelectTrigger id={id} aria-label={t('governance.opLabel')}>
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        {ROW_OPS.map((candidate) => (
                          <SelectItem key={candidate} value={candidate}>
                            {t(OP_LABEL_KEYS[candidate])}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                  )}
                </Field>
                {op === 'between' ? (
                  <div className="grid grid-cols-2 gap-3">
                    <TextField name="valueFrom" label={t('governance.valueFromLabel')} />
                    <TextField name="valueTo" label={t('governance.valueToLabel')} />
                  </div>
                ) : (
                  <TextField
                    name="valueFrom"
                    label={t('governance.valueLabel')}
                    {...(op === 'in' ? { hint: t('governance.valueListHint') } : {})}
                  />
                )}
              </>
            ) : (
              <Field name="hiddenText" label={t('governance.hiddenLabel')} hint={t('governance.hiddenHint')}>
                {({ id, describedBy, value, onChange }) => (
                  <textarea
                    id={id}
                    aria-describedby={describedBy}
                    rows={3}
                    value={value === undefined ? '' : String(value)}
                    onChange={(event) => onChange(event.target.value)}
                    placeholder={'orders.total\ncustomers.country'}
                    className="w-full rounded-md border border-border bg-surface px-2.5 py-2 text-xs text-fg placeholder:text-fg-subtle focus-visible:outline-2 focus-visible:outline-primary"
                  />
                )}
              </Field>
            )}

            <Field name="enabled" label={t('governance.enabledLabel')}>
              {({ id, value, onChange }) => (
                <div className="flex items-center gap-2">
                  <Switch
                    id={id}
                    checked={value !== false}
                    onCheckedChange={(checked) => onChange(checked)}
                  />
                  <span className="text-xs text-fg-muted">
                    {value !== false ? t('governance.enabledOn') : t('governance.enabledOff')}
                  </span>
                </div>
              )}
            </Field>

            {formError && (
              <p role="alert" className="text-2xs text-danger">
                {formError}
              </p>
            )}
          </div>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={props.onClose}>
              {t('common.cancel')}
            </Button>
            <SubmitButton label={editing ? t('governance.saveSubmit') : t('governance.createSubmit')} />
          </DialogFooter>
        </Form>
      </DialogContent>
    </Dialog>
  )
}

// ---- effective preview ---------------------------------------------------------

function EffectiveDialog(props: {
  dataSourceId: string
  users: User[]
  onClose: () => void
}) {
  const { t } = useTranslation()
  const [userId, setUserId] = useState('')
  const effective = useGetEffectivePolicies(props.dataSourceId, { user_id: userId }, { query: { enabled: userId !== '' } })
  const data = effective.data?.status === 200 ? effective.data.data : undefined

  return (
    <Dialog open onOpenChange={(open) => !open && props.onClose()}>
      <DialogContent className="max-w-lg">
        <DialogHeader>
          <DialogTitle>{t('governance.effectiveTitle')}</DialogTitle>
          <DialogDescription>{t('governance.effectiveDescription')}</DialogDescription>
        </DialogHeader>
        <div className="flex flex-col gap-3">
          <div className="flex flex-col gap-1">
            <Label htmlFor="effective-user">{t('governance.userLabel')}</Label>
            <Select value={userId} onValueChange={setUserId}>
              <SelectTrigger id="effective-user" aria-label={t('governance.userLabel')}>
                <SelectValue placeholder={t('governance.userPlaceholder')} />
              </SelectTrigger>
              <SelectContent>
                {props.users.map((user) => (
                  <SelectItem key={user.id} value={user.id}>
                    {user.name} ({user.email})
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          {userId !== '' && effective.isFetching && <Skeleton className="h-24 w-full" />}
          {data && (
            <div className="flex flex-col gap-2 text-xs">
              <p className="text-fg-muted">
                {t('governance.effectiveRole', { role: data.role })}
                {data.policy_version ? ' · ' + t('governance.effectiveVersion', { version: data.policy_version }) : ''}
              </p>
              {data.rows.length === 0 && data.hidden.length === 0 ? (
                <p>{t('governance.effectiveNone')}</p>
              ) : (
                <>
                  {data.rows.length > 0 && (
                    <div className="flex flex-col gap-1">
                      <p className="font-medium">{t('governance.effectiveRows')}</p>
                      <ul className="flex list-disc flex-col gap-0.5 ps-4">
                        {data.rows.map((rule) => (
                          <li key={rule.field} className="font-mono text-2xs">
                            {rule.field} {rule.op} {JSON.stringify(rule.value)}
                          </li>
                        ))}
                      </ul>
                    </div>
                  )}
                  {data.hidden.length > 0 && (
                    <div className="flex flex-col gap-1">
                      <p className="font-medium">{t('governance.effectiveHidden')}</p>
                      <div className="flex flex-wrap gap-1">
                        {data.hidden.map((key) => (
                          <Badge key={key} variant="warning" className="font-mono">
                            {key}
                          </Badge>
                        ))}
                      </div>
                    </div>
                  )}
                </>
              )}
              {data.policies.length > 0 && (
                <p className="text-2xs text-fg-subtle">
                  {t('governance.effectivePolicies', { names: data.policies.join(', ') })}
                </p>
              )}
            </div>
          )}
        </div>
        <DialogFooter>
          <Button type="button" variant="outline" onClick={props.onClose}>
            {t('common.close')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

// ---- page -----------------------------------------------------------------------

/**
 * Governance (admin): the row and column policies of a data source —
 * authoring, status against the published layer, and a preview of what a
 * given user's queries carry. The API validates every rule by planning a
 * probe query with it, so a policy that cannot apply is refused here, at
 * authoring time.
 */
export default function GovernancePage() {
  const { t } = useTranslation()
  const { user: me } = useSession()
  const [dataSourceId, setDataSourceId] = useState('')
  const [dialog, setDialog] = useState<DialogState | null>(null)
  const [preview, setPreview] = useState(false)
  const [pendingDelete, setPendingDelete] = useState<DataPolicy | null>(null)

  const sources = useListDataSources()
  const sourceItems = sources.data?.status === 200 ? sources.data.data.items : []
  const activeId = dataSourceId || sourceItems[0]?.id || ''

  const policies = useListDataPolicies(activeId, { query: { enabled: activeId !== '' } })
  const set = policies.data?.status === 200 ? policies.data.data : undefined
  const users = useListUsers({ page: 1, page_size: 100 })
  const userItems = users.data?.status === 200 ? users.data.data.items : []
  const userName = (id: string): string | undefined => userItems.find((user) => user.id === id)?.name

  const queryClient = useQueryClient()
  const invalidate = () => {
    if (activeId) void queryClient.invalidateQueries({ queryKey: getListDataPoliciesQueryKey(activeId) })
  }
  const remove = useMutation({
    mutationFn: (id: string) => deleteDataPolicy(id),
    onSuccess: () => {
      toast.success(t('governance.deletedToast'))
      setPendingDelete(null)
      invalidate()
    },
    onError: (error) => {
      toast.error(describePolicyError(error, t))
      setPendingDelete(null)
    },
  })
  const toggleEnabled = useMutation({
    mutationFn: (policy: DataPolicy) =>
      updateDataPolicy(policy.id, {
        ...(policy.kind === 'row' && policy.op !== undefined
          ? { field: policy.field ?? '', op: policy.op, value: policy.value }
          : { hidden: policy.hidden ?? [] }),
        enabled: !policy.enabled,
      }),
    onSuccess: invalidate,
    onError: (error) => toast.error(describePolicyError(error, t)),
  })

  if (!me || me.role !== 'admin') {
    return (
      <ErrorState
        title={t('governance.forbiddenTitle')}
        message={t('governance.forbiddenMessage')}
      />
    )
  }

  return (
    <div className="flex flex-col gap-4" data-testid="governance-page">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div className="flex flex-col gap-1">
          <h1 className="text-sm font-semibold text-fg">{t('governance.title')}</h1>
          <p className="text-xs text-fg-muted">{t('governance.subtitle')}</p>
        </div>
        <div className="flex items-center gap-2">
          <div className="flex flex-col gap-1">
            <Label htmlFor="governance-ds">{t('governance.dataSourceLabel')}</Label>
            <Select value={activeId} onValueChange={setDataSourceId}>
              <SelectTrigger id="governance-ds" className="w-56" aria-label={t('governance.dataSourceLabel')}>
                <SelectValue placeholder={t('governance.dataSourcePlaceholder')} />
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
          <Button
            type="button"
            variant="outline"
            className="mt-5"
            disabled={activeId === ''}
            onClick={() => setPreview(true)}
          >
            <Eye className="size-4" aria-hidden />
            {t('governance.previewButton')}
          </Button>
          <Button
            type="button"
            className="mt-5"
            disabled={activeId === ''}
            onClick={() => setDialog({ mode: 'create' })}
          >
            <Plus className="size-4" aria-hidden />
            {t('governance.addButton')}
          </Button>
        </div>
      </div>

      {sources.isLoading || (activeId !== '' && policies.isPending) ? (
        <div className="flex flex-col gap-2">
          <Skeleton className="h-10 w-full" />
          <Skeleton className="h-10 w-full" />
          <Skeleton className="h-10 w-full" />
        </div>
      ) : sources.isError ? (
        <ErrorState title={t('governance.loadError')} onRetry={() => void sources.refetch()} />
      ) : sourceItems.length === 0 ? (
        <EmptyState
          icon={Lock}
          title={t('governance.noSourcesTitle')}
          description={t('governance.noSourcesDescription')}
        />
      ) : set === undefined ? (
        <ErrorState title={t('governance.loadError')} onRetry={() => void policies.refetch()} />
      ) : (
        <Card>
          <CardContent className="flex flex-col gap-3 p-4">
            <p className="text-2xs text-fg-subtle">
              {set.semantic_version > 0
                ? t('governance.checkedAgainst', { version: set.semantic_version })
                : t('governance.checkedAgainstNone')}
            </p>
            {set.policies.length === 0 ? (
              <EmptyState
                icon={Lock}
                title={t('governance.emptyTitle')}
                description={t('governance.emptyDescription')}
                action={{ label: t('governance.addButton'), onClick: () => setDialog({ mode: 'create' }) }}
              />
            ) : (
              <div className="overflow-x-auto">
                <table className="w-full text-start text-xs">
                  <thead>
                    <tr className="border-b border-border text-start text-2xs uppercase tracking-wide text-fg-subtle">
                      <th scope="col" className="p-2 text-start font-medium">
                        {t('governance.tableName')}
                      </th>
                      <th scope="col" className="p-2 text-start font-medium">
                        {t('governance.tableRule')}
                      </th>
                      <th scope="col" className="p-2 text-start font-medium">
                        {t('governance.tableAppliesTo')}
                      </th>
                      <th scope="col" className="p-2 text-start font-medium">
                        {t('governance.tableStatus')}
                      </th>
                      <th scope="col" className="p-2 text-start font-medium">
                        {t('governance.tableEnabled')}
                      </th>
                      <th scope="col" className="p-2 text-start font-medium">
                        <span className="sr-only">{t('governance.tableActions')}</span>
                      </th>
                    </tr>
                  </thead>
                  <tbody>
                    {set.policies.map((policy) => (
                      <tr key={policy.id} className="border-b border-border last:border-0">
                        <td className="p-2">
                          <span className="font-medium text-fg">{policy.name}</span>
                          <span className="block text-2xs text-fg-subtle">
                            {t(`governance.kind.${policy.kind}`)} · {formatDate(policy.updated_at, 'en', 'short')}
                          </span>
                        </td>
                        <td className="max-w-56 p-2">
                          <span className="line-clamp-2 font-mono text-2xs" title={ruleLabel(policy, t)}>
                            {ruleLabel(policy, t)}
                          </span>
                        </td>
                        <td className="p-2 text-fg-muted">{appliesToLabel(policy, t, userName(policy.user_id ?? ''))}</td>
                        <td className="p-2">
                          <Badge variant={STATUS_VARIANTS[policy.status]}>{t(`governance.status.${policy.status}`)}</Badge>
                          {policy.problem && (
                            <Tooltip>
                              <TooltipTrigger asChild>
                                <button
                                  type="button"
                                  aria-label={t('governance.problemLabel')}
                                  className="ms-1 inline-flex text-warning"
                                >
                                  <ShieldAlert className="size-3.5" aria-hidden />
                                </button>
                              </TooltipTrigger>
                              <TooltipContent side="bottom" className="max-w-72">
                                {policy.problem.message}
                              </TooltipContent>
                            </Tooltip>
                          )}
                        </td>
                        <td className="p-2">
                          <Switch
                            checked={policy.enabled}
                            disabled={toggleEnabled.isPending}
                            aria-label={t('governance.enabledLabel')}
                            onCheckedChange={() => toggleEnabled.mutate(policy)}
                          />
                        </td>
                        <td className="p-2">
                          <div className="flex items-center justify-end gap-1">
                            <Tooltip>
                              <TooltipTrigger asChild>
                                <Button
                                  type="button"
                                  variant="ghost"
                                  size="sm"
                                  aria-label={t('governance.editAction')}
                                  onClick={() => setDialog({ mode: 'edit', policy })}
                                >
                                  <Pencil className="size-4" aria-hidden />
                                </Button>
                              </TooltipTrigger>
                              <TooltipContent>{t('governance.editAction')}</TooltipContent>
                            </Tooltip>
                            <Tooltip>
                              <TooltipTrigger asChild>
                                <Button
                                  type="button"
                                  variant="ghost"
                                  size="sm"
                                  aria-label={t('governance.deleteAction')}
                                  className="text-danger"
                                  onClick={() => setPendingDelete(policy)}
                                >
                                  <Trash2 className="size-4" aria-hidden />
                                </Button>
                              </TooltipTrigger>
                              <TooltipContent>{t('governance.deleteAction')}</TooltipContent>
                            </Tooltip>
                          </div>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </CardContent>
        </Card>
      )}

      {dialog && (
        <PolicyDialog
          state={dialog}
          dataSourceId={activeId}
          users={userItems}
          onClose={() => setDialog(null)}
        />
      )}
      {preview && <EffectiveDialog dataSourceId={activeId} users={userItems} onClose={() => setPreview(false)} />}

      <Dialog open={pendingDelete !== null} onOpenChange={(open) => !open && setPendingDelete(null)}>
        <DialogContent className="max-w-md">
          <DialogHeader>
            <DialogTitle>{t('governance.deleteTitle')}</DialogTitle>
            <DialogDescription>
              {t('governance.deleteDescription', { name: pendingDelete?.name ?? '' })}
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => setPendingDelete(null)}>
              {t('common.cancel')}
            </Button>
            <Button
              type="button"
              variant="destructive"
              disabled={remove.isPending}
              onClick={() => pendingDelete && remove.mutate(pendingDelete.id)}
            >
              {t('governance.deleteConfirm')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}
