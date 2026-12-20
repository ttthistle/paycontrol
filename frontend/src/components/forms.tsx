import { AlertCircle } from 'lucide-react'
import { useRef, useState } from 'react'
import { errorMessage } from '../shared/api'

export function useAction() {
  const inFlight = useRef(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  async function run(action: () => Promise<void>) {
    if (inFlight.current) return
    inFlight.current = true
    setBusy(true)
    setError('')
    try { await action() }
    catch (error) { setError(errorMessage(error)) }
    finally { inFlight.current = false; setBusy(false) }
  }

  return { busy, error, run, clearError: () => setError('') }
}

export function FormError({ message }: { message: string }) {
  return message ? <p className="error" role="alert"><AlertCircle size={17} />{message}</p> : null
}
