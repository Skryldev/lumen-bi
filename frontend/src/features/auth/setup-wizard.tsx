import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Navigate, useNavigate } from 'react-router-dom'
import { z } from 'zod'
import { ApiError } from '@/api/client'
import { useGetAuthSetupStatus } from '@/api/generated/auth/auth'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { Form, TextField, useFormStatus } from '@/components/forms/form'
import { Skeleton } from '@/components/ui/skeleton'
import { setup } from '@/features/auth/api'
import { useSession } from '@/features/auth/session'
import { emailSchema, nameSchema, passwordSchema } from '@/lib/validation'
import { useAuthStore } from '@/stores/auth'

const setupSchema = z.object({
  name: nameSchema,
  email: emailSchema,
  password: passwordSchema,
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
 * First-run wizard: creates the initial admin. Public, but redirects to
 * /login as soon as the server reports setup is no longer pending (409
 * races included).
 */
export default function SetupWizard() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const { status } = useSession()
  const setSession = useAuthStore((s) => s.setSession)
  const [errorKey, setErrorKey] = useState<string | null>(null)

  const setupStatus = useGetAuthSetupStatus()

  const setupMutation = useMutation({
    mutationFn: (input: z.infer<typeof setupSchema>) => setup(input),
    onSuccess: (session) => {
      setSession(session.user, session.access_token)
      // setup_required has flipped — drop the cached true.
      void queryClient.invalidateQueries()
      navigate('/', { replace: true })
    },
    onError: (error) => {
      // Someone else completed setup meanwhile → normal sign-in flow.
      if (error instanceof ApiError && error.status === 409) {
        navigate('/login', { replace: true })
        return
      }
      setErrorKey('common.errorGeneric')
    },
  })

  if (status === 'authenticated') return <Navigate to="/" replace />
  if (setupStatus.data && !setupStatus.data.data.setup_required) {
    return <Navigate to="/login" replace />
  }

  return (
    <div className="flex min-h-screen items-center justify-center bg-bg p-4 text-fg">
      <Card className="w-full max-w-sm">
        <CardContent className="flex flex-col gap-4 p-6">
          <div className="flex flex-col items-center gap-1.5 text-center">
            <img src="/favicon.svg" alt="" className="size-8" />
            <h1 className="text-lg font-semibold tracking-tight">{t('auth.setupTitle')}</h1>
            <p className="text-xs text-fg-muted">{t('auth.setupSubtitle')}</p>
          </div>
          {setupStatus.isPending ? (
            <div className="flex flex-col gap-3" aria-busy="true">
              <Skeleton className="h-9 w-full" />
              <Skeleton className="h-9 w-full" />
              <Skeleton className="h-9 w-full" />
            </div>
          ) : (
            <Form
              schema={setupSchema}
              defaultValues={{ name: '', email: '', password: '' }}
              onSubmit={(values) => {
                setErrorKey(null)
                setupMutation.mutate(values)
              }}
              className="flex flex-col gap-3"
            >
              <TextField name="name" label={t('auth.name')} />
              <TextField name="email" type="email" label={t('auth.email')} />
              <TextField
                name="password"
                type="password"
                label={t('auth.password')}
                hint={t('auth.passwordPolicyHint')}
              />
              {errorKey && (
                <p role="alert" className="text-2xs text-danger">
                  {t(errorKey)}
                </p>
              )}
              <SubmitButton label={t('auth.setupSubmit')} />
            </Form>
          )}
        </CardContent>
      </Card>
    </div>
  )
}
