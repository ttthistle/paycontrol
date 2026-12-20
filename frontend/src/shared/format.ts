import type { Client, OrderStatus } from './api'

const rubles = new Intl.NumberFormat('ru-RU', {
  style: 'currency', currency: 'RUB', minimumFractionDigits: 0, maximumFractionDigits: 2,
})

export const statusLabels: Record<OrderStatus, string> = {
  expected: 'Ожидается', overdue: 'Просрочено', paid: 'Оплачено',
}

export function money(kopecks: number) {
  return rubles.format(kopecks / 100)
}

export function dateLabel(date: string) {
  const day = date.length === 10 ? new Date(`${date}T12:00:00`) : new Date(date)
  return new Intl.DateTimeFormat('ru-RU', { day: 'numeric', month: 'short' }).format(day).replace(/\.$/, '')
}

export function dateInput(offset = 0) {
  const day = new Date()
  day.setDate(day.getDate() + offset)
  return localDateInput(day)
}

export function localDateInput(day: Date) {
  const year = String(day.getFullYear()).padStart(4, '0')
  const month = String(day.getMonth() + 1).padStart(2, '0')
  const date = String(day.getDate()).padStart(2, '0')
  return `${year}-${month}-${date}`
}

export function initials(name: string) {
  return name.trim().split(/\s+/).slice(0, 2).map(word => word[0]).join('').toUpperCase()
}

export function clientContacts(client: Client) {
  return [formatClientPhone(client.phone), client.email, client.contacts].filter(Boolean)
}

export function formatClientPhone(value: string) {
  const phone = value.trimStart()
  if (!/^\+?[\d\s().-]*$/.test(phone)) return value

  const digits = phone.replace(/\D/g, '')
  if (!digits || digits.length > 11) return value

  let prefix = '+7'
  let local = digits
  if (phone.startsWith('+')) {
    if (!phone.startsWith('+7')) return value
    local = digits.slice(1)
  } else if (digits.length === 10 && /^\d+$/.test(phone)) {
    // Вставленный номер из десяти цифр может начинаться, например, с 800.
    local = digits
  } else if (digits.startsWith('7') || digits.startsWith('8')) {
    prefix = digits.startsWith('8') ? '8' : '+7'
    local = digits.slice(1)
  } else if (!digits.startsWith('9') || digits.length > 10) {
    return value
  }

  let formatted = prefix
  if (local.length > 0) formatted += ` (${local.slice(0, 3)}`
  if (local.length > 3) formatted += `) ${local.slice(3, 6)}`
  if (local.length > 6) formatted += `-${local.slice(6, 8)}`
  if (local.length > 8) formatted += `-${local.slice(8, 10)}`
  return formatted
}

// Преобразуем введённые рубли в целое число копеек для Go API.
export function amountInKopecks(value: string) {
  const input = value.trim().replace(/\s+/g, '').replace(',', '.')
  if (!/^\d+(?:\.\d{1,2})?$/.test(input)) throw new Error('Укажите сумму в рублях, например 12500 или 12500,50.')
  const [whole, fraction = ''] = input.split('.')
  const amount = Number(whole) * 100 + Number(fraction.padEnd(2, '0'))
  if (amount < 1 || amount > 1_000_000_000_000) throw new Error('Укажите сумму от 0,01 до 10 000 000 000 ₽.')
  return amount
}
