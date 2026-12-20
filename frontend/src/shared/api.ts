export type OrderStatus = 'expected' | 'overdue' | 'paid'

export type User = { id: number; email: string; display_name: string; reminders_enabled: boolean }
export type Client = { id: number; name: string; contacts: string; phone: string; email: string; notes: string; archived_at: string | null }
export type Order = {
  id: number
  client_id: number
  client_name: string
  title: string
  notes: string
  amount_minor: number
  paid_minor: number
  balance_minor: number
  due_date: string
  currency: 'RUB'
  status: OrderStatus
  archived_at: string | null
}
export type Payment = { id: number; obligation_id: number; amount_minor: number; paid_at: string }
export type Reminder = {
  id: number
  obligation_id: number
  type: 'before_due' | 'overdue'
  scheduled_at: string
  status: string
  attempts: number
  delivery_mode: 'log' | 'smtp' | null
  sent_at: string | null
}

export class ApiError extends Error {
  status: number

  constructor(status: number, message: string) {
    super(message)
    this.status = status
  }
}

export async function api<T>(path: string, method = 'GET', body?: object, paymentKey?: string): Promise<T> {
  const headers = new Headers({ Accept: 'application/json' })
  if (method !== 'GET') headers.set('X-CSRF-Protection', '1')
  if (body) headers.set('Content-Type', 'application/json')
  if (paymentKey) headers.set('Idempotency-Key', paymentKey)

  let response: Response
  try {
    response = await fetch(`/api${path}`, {
      method,
      headers,
      credentials: 'same-origin',
      body: body && JSON.stringify(body),
    })
  } catch {
    throw new ApiError(0, 'Не удалось подключиться к серверу. Проверьте запуск PayControl.')
  }

  if (response.status === 204) return undefined as T
  const data = await response.json().catch(() => null)
  if (!response.ok || data === null) {
    const message = data?.error ?? (response.status >= 500
      ? 'Сервер временно недоступен. Проверьте запуск PayControl.'
      : 'Не удалось выполнить запрос.')
    throw new ApiError(response.status, message)
  }

  return data as T
}

export function errorMessage(error: unknown) {
  return error instanceof Error ? error.message : 'Не удалось выполнить запрос.'
}
