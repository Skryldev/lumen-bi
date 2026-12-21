import { useEffect, useState } from 'react'

/**
 * Debounce a fast-changing value (search inputs) before it reaches the API.
 * The returned value trails `value` by `delayMs` and stays in sync otherwise.
 */
export function useDebouncedValue<T>(value: T, delayMs = 300): T {
  const [debounced, setDebounced] = useState(value)
  useEffect(() => {
    const timer = window.setTimeout(() => setDebounced(value), delayMs)
    return () => window.clearTimeout(timer)
  }, [value, delayMs])
  return debounced
}
