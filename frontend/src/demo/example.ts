import type { Client, Order, Payment, Reminder } from '../shared/api'
import { dateInput } from '../shared/format'

const names = ['Студия Форма', 'Бюро Пиксель', 'Север Студия', 'Мария Волкова', 'Клевер', 'Точка и Линия']

export const exampleClients: Client[] = names.map((name, index) => ({
  id: index + 1, name, contacts: '', phone: '', email: '', notes: '', archived_at: null,
}))

function exampleOrder(id: number, title: string, amount: number, paid: number, offset: number): Order {
  return {
    id, client_id: id, client_name: names[id - 1], title, notes: '', amount_minor: amount * 100,
    paid_minor: paid * 100, balance_minor: (amount - paid) * 100,
    status: amount === paid ? 'paid' : offset < 0 ? 'overdue' : 'expected',
    due_date: dateInput(offset), currency: 'RUB', archived_at: null,
  }
}

// Эти записи нужны, чтобы посмотреть интерфейс до входа в аккаунт.
export const exampleOrders = [
  exampleOrder(1, 'Фирменный стиль', 64_000, 32_000, 5),
  exampleOrder(2, 'Лендинг для запуска', 42_000, 14_000, -3),
  exampleOrder(3, 'Редизайн сайта', 58_000, 58_000, -6),
  exampleOrder(4, 'Серия иллюстраций', 24_000, 0, 9),
  exampleOrder(5, 'Презентация продукта', 36_000, 36_000, -9),
  exampleOrder(6, 'Дизайн рассылки', 18_000, 0, 16),
]

export function examplePayments(order: Order): Payment[] {
  return order.paid_minor > 0 ? [{
    id: order.id, obligation_id: order.id, amount_minor: order.paid_minor, paid_at: dateInput(-10),
  }] : []
}

export const exampleReminders: Reminder[] = [{
  id: 1, obligation_id: 2, type: 'overdue', scheduled_at: dateInput(-2),
  status: 'sent', attempts: 1, delivery_mode: 'log', sent_at: dateInput(-2),
}]
