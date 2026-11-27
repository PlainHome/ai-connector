// Runs one API call at a time and keeps its error for an ErrorNotice.
import { useCallback, useEffect, useRef, useState } from 'react'
import { ApiError } from './api/client.ts'

export function toApiError(e: unknown): ApiError {
  return e instanceof ApiError ? e : new ApiError(-1, 'error.unknown')
}

export interface Call {
  busy: boolean
  error: ApiError | null
  run: <R>(fn: () => Promise<R>) => Promise<R | undefined>
  clear: () => void
}

export function useCall(): Call {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<ApiError | null>(null)
  const alive = useRef(true)
  useEffect(() => {
    alive.current = true
    return () => {
      alive.current = false
    }
  }, [])
  const run = useCallback(async <R,>(fn: () => Promise<R>): Promise<R | undefined> => {
    setBusy(true)
    setError(null)
    try {
      return await fn()
    } catch (e) {
      if (alive.current) setError(toApiError(e))
      return undefined
    } finally {
      if (alive.current) setBusy(false)
    }
  }, [])
  const clear = useCallback(() => setError(null), [])
  return { busy, error, run, clear }
}
