import { z } from 'zod'

/**
 * Shared form schemas. Validation messages are i18n keys — the form kit
 * resolves them with `t()` at render time, so schemas stay language-free.
 */

export const nameSchema = z
  .string()
  .min(1, 'validation.required')
  .max(100, 'validation.nameLength')

export const emailSchema = z
  .string()
  .min(1, 'validation.required')
  .email('validation.email')

export const passwordSchema = z
  .string()
  .min(1, 'validation.required')
  .min(10, 'validation.passwordPolicy')
  .refine((value) => passwordClassCount(value) >= 3, 'validation.passwordPolicy')

/** Count character classes present (lower, upper, digit, symbol). */
export function passwordClassCount(value: string): number {
  let classes = 0
  if (/[a-z]/.test(value)) classes += 1
  if (/[A-Z]/.test(value)) classes += 1
  if (/[0-9]/.test(value)) classes += 1
  if (/[^A-Za-z0-9]/.test(value)) classes += 1
  return classes
}
