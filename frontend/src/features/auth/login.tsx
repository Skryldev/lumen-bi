import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Navigate, useLocation, useNavigate } from 'react-router-dom'
import { z } from 'zod'
import { ApiError } from '@/api/client'
import { useGetAuthSetupStatus } from '@/api/generated/auth/auth'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { Form, TextField, useFormStatus } from '@/components/forms/form'
import { login } from '@/features/auth/api'
import { useSession } from '@/features/auth/session'
import { emailSchema } from '@/lib/validation'
import { useAuthStore } from '@/stores/auth'

const loginSchema = z.object({
  email: emailSchema,
  password: z.string().min(1, 'validation.required'),
})

function SubmitButton({ label }: { label: string }) {
  const { isSubmitting } = useFormStatus()
  return (
    <Button type="submit" disabled={isSubmitting}>
      {label}
    </Button>
  )
}

/**
 * Public sign-in page (rendered outside the app shell). Users are created
 * by admins — there is deliberately no registration link here. A fresh
 * instance is redirected to /setup instead.
 */
export default function Login() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const location = useLocation()
  const queryClient = useQueryClient()
  const { status } = useSession()
  const setSession = useAuthStore((s) => s.setSession)
  const [errorKey, setErrorKey] = useState<string | null>(null)

  // Deep-link support: RequireAuth stashed the original path in router state.
  const state = location.state as { from?: string } | null
  const from = typeof state?.from === 'string' && state.from.startsWith('/') ? state.from : '/'

  const setupStatus = useGetAuthSetupStatus()

  const loginMutation = useMutation({
    mutationFn: (input: z.infer<typeof loginSchema>) => login(input),
    onSuccess: (session) => {
      setSession(session.user, session.access_token)
      // Anything cached while anonymous (setup status, failed /me) is stale.
      void queryClient.invalidateQueries()
      navigate(from, { replace: true })
    },
    onError: (error) => {
      if (error instanceof ApiError && error.status === 429) setErrorKey('auth.errorRateLimited')
      else if (error instanceof ApiError && error.status === 401) setErrorKey('auth.errorInvalidCredentials')
      else setErrorKey('common.errorGeneric')
    },
  })

  // Already signed in (e.g. navigated here manually) → straight home.
  if (status === 'authenticated') return <Navigate to="/" replace />
  // First run: the very first visitor must create the admin account.
  if (setupStatus.data && setupStatus.data.data.setup_required) {
    return <Navigate to="/setup" replace />
  }

  return (
    <div className="flex min-h-screen items-center justify-center bg-bg p-4 text-fg">
      <Card className="w-full max-w-sm">
        <CardContent className="flex flex-col gap-4 p-6">
          <div className="flex flex-col items-center gap-1.5 text-center">
            <img src="/favicon.svg" alt="" className="size-8" />
            <h1 className="text-lg font-semibold tracking-tight">{t('auth.loginTitle')}</h1>
            <p className="text-xs text-fg-muted">{t('auth.loginSubtitle')}</p>
          </div>
          <Form
            schema={loginSchema}
            defaultValues={{ email: '', password: '' }}
            onSubmit={(values) => {
              setErrorKey(null)
              loginMutation.mutate(values)
            }}
            className="flex flex-col gap-3"
          >
            <TextField name="email" type="email" label={t('auth.email')} />
            <TextField name="password" type="password" label={t('auth.password')} />
            {errorKey && (
              <p role="alert" className="text-2xs text-danger">
                {t(errorKey)}
              </p>
            )}
            <SubmitButton label={t('auth.signIn')} />
          </Form>
        </CardContent>
      </Card>
    </div>
  )
}
