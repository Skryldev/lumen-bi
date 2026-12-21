import { useMutation, useQueryClient } from '@tanstack/react-query'
import { ChevronLeft, ChevronRight, KeyRound, Plus, Search } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { z } from 'zod'
import { ApiError } from '@/api/client'
import { Role } from '@/api/generated/model'
import type { User as ApiUser, UserCreate, UserUpdate } from '@/api/generated/model'
import { createUser, updateUser, useListUsers } from '@/api/generated/users/users'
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
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Skeleton } from '@/components/ui/skeleton'
import { Switch } from '@/components/ui/switch'
import { Field, Form, TextField, useFormStatus } from '@/components/forms/form'
import { useSession } from '@/features/auth/session'
import { useDebouncedValue } from '@/hooks/use-debounced-value'
import { formatDate } from '@/lib/format/dates'
import { formatNumber } from '@/lib/format/numbers'
import { emailSchema, nameSchema, passwordSchema } from '@/lib/validation'
import { useUiStore } from '@/stores/ui'

const PAGE_SIZE = 20

const ROLE_LABEL_KEYS: Record<Role, string> = {
  admin: 'users.roleAdmin',
  editor: 'users.roleEditor',
  viewer: 'users.roleViewer',
}

const ROLE_BADGE_VARIANTS: Record<Role, 'default' | 'info' | 'secondary'> = {
  admin: 'default',
  editor: 'info',
  viewer: 'secondary',
}

const createUserSchema = z.object({
  name: nameSchema,
  email: emailSchema,
  password: passwordSchema,
  role: z.enum(['admin', 'editor', 'viewer']),
})

const resetPasswordSchema = z.object({
  password: passwordSchema,
})

/** Toast text for a row-action failure, per the API's guardrail codes. */
function describeUpdateError(error: unknown, t: (key: string) => string): string {
  if (error instanceof ApiError) {
    if (error.status === 409) return t('users.errorLastAdmin')
    if (error.status === 403) return t('users.errorSelfRole')
  }
  return t('users.errorUpdate')
}

/** Inline error block: generic i18n message + raw server details (weak passwords). */
function FormError({ error }: { error: { key: string; details: string[] } | null }) {
  const { t } = useTranslation()
  if (!error) return null
  return (
    <div role="alert" className="flex flex-col gap-0.5 text-2xs text-danger">
      <p>{t(error.key)}</p>
      {error.details.map((detail, i) => (
        <p key={`${i}-${detail}`}>{detail}</p>
      ))}
    </div>
  )
}

function SubmitButton({ label, pending }: { label: string; pending?: boolean }) {
  const { isSubmitting } = useFormStatus()
  return (
    <Button type="submit" disabled={isSubmitting || pending}>
      {label}
    </Button>
  )
}

/** Role picker shared by the create dialog and the role field. */
function RoleSelect(props: {
  id?: string
  className?: string
  label: string
  value: Role | undefined
  invalid?: boolean | undefined
  describedBy?: string | undefined
  disabled?: boolean
  onValueChange: (value: Role) => void
}) {
  const { t } = useTranslation()
  return (
    <Select
      value={props.value}
      disabled={props.disabled}
      onValueChange={(value) => props.onValueChange(value as Role)}
    >
      <SelectTrigger
        {...(props.id ? { id: props.id } : {})}
        aria-label={props.label}
        aria-invalid={props.invalid}
        aria-describedby={props.describedBy}
        {...(props.className ? { className: props.className } : { className: 'w-full' })}
      >
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        {Object.values(Role).map((role) => (
          <SelectItem key={role} value={role}>
            {t(ROLE_LABEL_KEYS[role])}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  )
}

/**
 * Admin user management: paginated list with debounced search, create-user
 * dialog, inline role change, active toggle and password reset.
 */
export default function UsersPage() {
  const { t } = useTranslation()
  const locale = useUiStore((s) => s.locale)
  const queryClient = useQueryClient()
  const { user: me } = useSession()

  const [page, setPage] = useState(1)
  const [q, setQ] = useState('')
  const debouncedQ = useDebouncedValue(q)
  const [createOpen, setCreateOpen] = useState(false)
  const [resetTarget, setResetTarget] = useState<ApiUser | null>(null)

  const usersQuery = useListUsers({
    page,
    page_size: PAGE_SIZE,
    ...(debouncedQ ? { q: debouncedQ } : {}),
  })
  const list = usersQuery.data?.status === 200 ? usersQuery.data.data : undefined
  const total = list?.total ?? 0
  const pageCount = Math.max(1, Math.ceil(total / PAGE_SIZE))

  const invalidateUsers = () => void queryClient.invalidateQueries({ queryKey: ['/api/users'] })

  const patchMutation = useMutation({
    mutationFn: ({ id, patch }: { id: string; patch: UserUpdate }) => updateUser(id, patch),
    onSuccess: () => {
      invalidateUsers()
      toast.success(t('users.updatedToast'))
    },
    onError: (error) => {
      toast.error(describeUpdateError(error, t))
    },
  })

  const resetMutation = useMutation({
    mutationFn: ({ id, password }: { id: string; password: string }) =>
      updateUser(id, { password }),
    onSuccess: () => {
      invalidateUsers()
      toast.success(t('users.resetDoneToast'))
      setResetTarget(null)
    },
    onError: (error) => {
      toast.error(describeUpdateError(error, t))
    },
  })

  const patchPendingFor = (id: string): boolean =>
    patchMutation.isPending && patchMutation.variables?.id === id

  return (
    <div className="mx-auto flex max-w-5xl flex-col gap-4">
      <div className="flex flex-wrap items-center gap-3">
        <h1 className="text-lg font-semibold tracking-tight">{t('users.title')}</h1>
        <Button size="sm" className="ms-auto" onClick={() => setCreateOpen(true)}>
          <Plus aria-hidden /> {t('users.createTitle')}
        </Button>
      </div>

      {/* Search — name/email substring, debounced before hitting the API. */}
      <div className="relative max-w-sm">
        <Search className="absolute start-2.5 top-1/2 size-4 -translate-y-1/2 text-fg-subtle" aria-hidden />
        <Input
          value={q}
          onChange={(e) => {
            setQ(e.target.value)
            setPage(1)
          }}
          placeholder={t('common.search')}
          aria-label={t('users.searchPlaceholder')}
          className="ps-8"
        />
      </div>

      {usersQuery.isError ? (
        <ErrorState
          title={t('states.errorTitle')}
          {...(usersQuery.error instanceof ApiError ? { requestId: usersQuery.error.requestId } : {})}
          onRetry={() => void usersQuery.refetch()}
        />
      ) : (
        <Card className="overflow-hidden">
          <CardContent className="p-0">
            <div className="overflow-x-auto">
              <table className="w-full text-xs">
                <thead>
                  <tr className="border-b border-border text-fg-subtle">
                    <th scope="col" className="px-3 py-2.5 text-start font-medium">{t('users.name')}</th>
                    <th scope="col" className="px-3 py-2.5 text-start font-medium">{t('users.email')}</th>
                    <th scope="col" className="px-3 py-2.5 text-start font-medium">{t('users.role')}</th>
                    <th scope="col" className="px-3 py-2.5 text-start font-medium">{t('users.active')}</th>
                    <th scope="col" className="px-3 py-2.5 text-start font-medium">{t('users.created')}</th>
                    <th scope="col" className="px-3 py-2.5 text-start font-medium">{t('common.actions')}</th>
                  </tr>
                </thead>
                {usersQuery.isPending ? (
                  <tbody aria-busy="true">
                    {Array.from({ length: 5 }, (_, i) => (
                      <tr key={i} className="border-b border-border">
                        {Array.from({ length: 6 }, (_, j) => (
                          <td key={j} className="px-3 py-3">
                            <Skeleton className="h-4 w-24" />
                          </td>
                        ))}
                      </tr>
                    ))}
                  </tbody>
                ) : (
                  <tbody>
                    {(list?.items ?? []).map((user) => {
                      const isSelf = me?.id === user.id
                      return (
                        <tr key={user.id} className="border-b border-border last:border-b-0">
                          <td className="px-3 py-2.5 font-medium text-fg">{user.name}</td>
                          <td className="px-3 py-2.5 text-fg-muted">{user.email}</td>
                          <td className="px-3 py-2.5">
                            <div className="flex items-center gap-2">
                              <Badge variant={ROLE_BADGE_VARIANTS[user.role]}>
                                {t(ROLE_LABEL_KEYS[user.role])}
                              </Badge>
                              {/* Server 403s self-role changes; disable up front for clarity. */}
                              <RoleSelect
                                className="h-8 w-28"
                                label={t('users.roleSelectFor', { name: user.name })}
                                value={user.role}
                                disabled={isSelf || patchPendingFor(user.id)}
                                onValueChange={(value) => {
                                  patchMutation.mutate({ id: user.id, patch: { role: value } })
                                }}
                              />
                            </div>
                          </td>
                          <td className="px-3 py-2.5">
                            <Switch
                              checked={user.is_active}
                              disabled={patchPendingFor(user.id)}
                              onCheckedChange={(checked) => {
                                patchMutation.mutate({ id: user.id, patch: { is_active: checked } })
                              }}
                              aria-label={t('users.active')}
                            />
                          </td>
                          <td className="tabular px-3 py-2.5 text-fg-muted">
                            {formatDate(user.created_at, locale, 'medium')}
                          </td>
                          <td className="px-3 py-2.5">
                            <Button
                              variant="ghost"
                              size="icon"
                              aria-label={t('users.resetTitle')}
                              onClick={() => setResetTarget(user)}
                            >
                              <KeyRound aria-hidden />
                            </Button>
                          </td>
                        </tr>
                      )
                    })}
                    {list && list.items.length === 0 && (
                      <tr>
                        <td colSpan={6} className="p-4">
                          <EmptyState title={t('users.empty')} />
                        </td>
                      </tr>
                    )}
                  </tbody>
                )}
              </table>
            </div>
          </CardContent>
        </Card>
      )}

      {/* Pagination */}
      <div className="flex items-center justify-between gap-2">
        <span className="text-2xs text-fg-muted">
          {t('users.pageOf', { page: formatNumber(page), total: formatNumber(pageCount) })}
        </span>
        <div className="flex gap-2">
          <Button
            variant="outline"
            size="sm"
            disabled={page <= 1}
            onClick={() => setPage((p) => p - 1)}
          >
            <ChevronLeft className="rtl:-scale-x-100" aria-hidden /> {t('common.prev')}
          </Button>
          <Button
            variant="outline"
            size="sm"
            disabled={page >= pageCount}
            onClick={() => setPage((p) => p + 1)}
          >
            {t('common.next')} <ChevronRight className="rtl:-scale-x-100" aria-hidden />
          </Button>
        </div>
      </div>

      <CreateUserDialog
        open={createOpen}
        onOpenChange={setCreateOpen}
        onCreated={(created) => {
          invalidateUsers()
          toast.success(t('users.createdToast', { name: created.name }))
          setCreateOpen(false)
        }}
      />

      <ResetPasswordDialog
        target={resetTarget}
        onClose={() => setResetTarget(null)}
        onSubmit={(id, password) => resetMutation.mutate({ id, password })}
        pending={resetMutation.isPending}
      />
    </div>
  )
}

interface CreateUserDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  onCreated: (created: ApiUser) => void
}

function CreateUserDialog({ open, onOpenChange, onCreated }: CreateUserDialogProps) {
  const { t } = useTranslation()
  const [error, setError] = useState<{ key: string; details: string[] } | null>(null)

  const createMutation = useMutation({
    mutationFn: (input: UserCreate) => createUser(input),
    onSuccess: (res) => {
      // apiFetch throws on non-2xx, so only the 201 member ever arrives here.
      if (res.status === 201) onCreated(res.data)
    },
    onError: (err) => {
      if (err instanceof ApiError) {
        if (err.status === 409) {
          setError({ key: 'users.errorEmailTaken', details: [] })
        } else if (err.status === 400) {
          // Weak password: generic message + the server's per-field details.
          setError({ key: 'users.errorInvalidInput', details: err.details.map((d) => d.msg) })
        } else {
          setError({ key: 'users.errorCreate', details: [] })
        }
      } else {
        setError({ key: 'users.errorCreate', details: [] })
      }
    },
  })

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        setError(null)
        onOpenChange(next)
      }}
    >
      <DialogContent aria-describedby="create-user-desc" className="max-w-sm">
        <DialogHeader>
          <DialogTitle>{t('users.createTitle')}</DialogTitle>
          <DialogDescription id="create-user-desc">{t('auth.passwordPolicyHint')}</DialogDescription>
        </DialogHeader>
        <Form
          schema={createUserSchema}
          defaultValues={{ name: '', email: '', password: '', role: 'viewer' }}
          onSubmit={(values) => {
            setError(null)
            createMutation.mutate(values)
          }}
          className="flex flex-col gap-3"
        >
          <TextField name="name" label={t('users.name')} />
          <TextField name="email" type="email" label={t('users.email')} />
          <TextField
            name="password"
            type="password"
            label={t('users.password')}
            hint={t('auth.passwordPolicyHint')}
          />
          <Field name="role" label={t('users.role')}>
            {({ id, value, onChange, invalid, describedBy }) => (
              <RoleSelect
                label={t('users.role')}
                id={id}
                value={typeof value === 'string' && value !== '' ? (value as Role) : undefined}
                invalid={invalid}
                describedBy={describedBy}
                onValueChange={(v) => onChange(v)}
              />
            )}
          </Field>
          <FormError error={error} />
          <DialogFooter>
            <SubmitButton label={t('common.create')} />
          </DialogFooter>
        </Form>
      </DialogContent>
    </Dialog>
  )
}

interface ResetPasswordDialogProps {
  target: ApiUser | null
  onClose: () => void
  onSubmit: (id: string, password: string) => void
  pending: boolean
}

function ResetPasswordDialog({ target, onClose, onSubmit, pending }: ResetPasswordDialogProps) {
  const { t } = useTranslation()
  return (
    <Dialog open={target !== null} onOpenChange={(next) => !next && onClose()}>
      <DialogContent aria-describedby="reset-password-desc" className="max-w-sm">
        {target && (
          <>
            <DialogHeader>
              <DialogTitle>{t('users.resetTitle')}</DialogTitle>
              <DialogDescription id="reset-password-desc">
                {t('users.resetFor', { name: target.name })}
              </DialogDescription>
            </DialogHeader>
            <Form
              schema={resetPasswordSchema}
              defaultValues={{ password: '' }}
              onSubmit={(values) => onSubmit(target.id, values.password)}
              className="flex flex-col gap-3"
            >
              <TextField
                name="password"
                type="password"
                label={t('users.newPassword')}
                hint={t('auth.passwordPolicyHint')}
              />
              <DialogFooter>
                <SubmitButton label={t('users.resetSubmit')} pending={pending} />
              </DialogFooter>
            </Form>
          </>
        )}
      </DialogContent>
    </Dialog>
  )
}
