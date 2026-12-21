import { zodResolver } from '@hookform/resolvers/zod'
import { FormProvider, useForm, useFormContext } from 'react-hook-form'
import type { Resolver, SubmitHandler, UseFormReturn } from 'react-hook-form'
import type { z } from 'zod'
import { Hint } from '@/components/forms/hint'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import { useId, type ReactNode } from 'react'

/**
 * Unified form kit: one RHF form per Zod schema. Validation messages are i18n
 * keys resolved at render time — schemas stay language-free. RHF owns async
 * submit state; submit buttons read useFormStatus().
 *
 * RHF's generics and Zod inference don't compose losslessly, so internally the
 * form is Record<string, unknown>-typed and casts are contained here — the
 * only file exempted from the no-any rule (eslint config mirrors this).
 */

type AnyForm = UseFormReturn<Record<string, unknown>>

interface FormProps<TSchema extends z.ZodType> {
  schema: TSchema
  defaultValues: Record<string, unknown>
  onSubmit: (values: z.infer<TSchema>) => unknown | Promise<unknown>
  children: ReactNode | ((form: AnyForm) => ReactNode)
  className?: string
  mode?: 'onSubmit' | 'onBlur' | 'onChange' | 'onTouched' | 'all'
}

export function Form<TSchema extends z.ZodType>({
  schema,
  defaultValues,
  onSubmit,
  children,
  className,
  mode = 'onTouched',
}: FormProps<TSchema>) {
  const form = useForm<Record<string, unknown>>({
    resolver: zodResolver(schema as never) as unknown as Resolver<Record<string, unknown>>,
    defaultValues,
    mode,
  })
  const handleSubmit = form.handleSubmit(onSubmit as unknown as SubmitHandler<Record<string, unknown>>)
  return (
    <FormProvider {...(form as unknown as AnyForm)}>
      <form noValidate onSubmit={handleSubmit} className={className}>
        {typeof children === 'function' ? children(form as unknown as AnyForm) : children}
      </form>
    </FormProvider>
  )
}

interface FieldRenderProps {
  id: string
  describedBy: string | undefined
  value: unknown
  onChange: (value: unknown) => void
  onBlur: () => void
  name: string
  invalid: boolean
}

interface FieldProps {
  name: string
  label: string
  hint?: string
  children: (props: FieldRenderProps) => ReactNode
  className?: string
}

/**
 * Field wires one schema property to a label, hint and error message.
 * `children` is a render prop receiving bindings, keeping inputs dumb.
 */
export function Field({ name, label, hint, children, className }: FieldProps) {
  const form = useFormContext<Record<string, unknown>>()
  const { t } = useTranslation()
  const id = useId()
  const error: unknown = form.formState.errors[name]
  const rawMessage =
    error && typeof error === 'object' && 'message' in error && typeof error.message === 'string'
      ? error.message
      : undefined
  const message = rawMessage ? t(rawMessage) : undefined
  const hintId = hint ? `${id}-hint` : undefined
  return (
    <div className={cn('flex flex-col gap-1.5', className)}>
      <Label htmlFor={id} className={cn(message && 'text-danger')}>
        {label}
      </Label>
      {children({
        id,
        describedBy: hintId,
        value: form.watch(name),
        onChange: (v) => form.setValue(name, v, { shouldDirty: true, shouldValidate: true }),
        onBlur: () => void form.trigger(name),
        name,
        invalid: Boolean(message),
      })}
      {message ? (
        <p role="alert" className="text-2xs text-danger">
          {message}
        </p>
      ) : (
        hint && hintId && <Hint id={hintId}>{hint}</Hint>
      )}
    </div>
  )
}

/** Convenience: text input bound to a Field. */
export function TextField(props: Omit<FieldProps, 'children'> & { type?: string; placeholder?: string }) {
  const { type = 'text', placeholder, ...fieldProps } = props
  return (
    <Field {...fieldProps}>
      {({ id, describedBy, value, onChange, onBlur, invalid }) => (
        <Input
          id={id}
          type={type}
          placeholder={placeholder}
          aria-describedby={describedBy}
          value={typeof value === 'string' ? value : ''}
          onChange={(e) => onChange(e.target.value)}
          onBlur={onBlur}
          aria-invalid={invalid}
        />
      )}
    </Field>
  )
}

/** Standard RHF submit state for buttons. */
export function useFormStatus(): { isSubmitting: boolean; isValid: boolean } {
  const form = useFormContext<Record<string, unknown>>()
  return { isSubmitting: form.formState.isSubmitting, isValid: form.formState.isValid }
}

/** Guard for unsaved changes — used by route leave confirmation (Phase 2+). */
export function useFormDirty(): boolean {
  const form = useFormContext<Record<string, unknown>>()
  return form.formState.isDirty
}
 