import { CalendarDays, ChevronDown, Pencil, Plus, Trash2, Wallet } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import type { FormEvent } from 'react'
import { RowActions } from '../../components/RowActions'
import { FormError, useAction } from '../../components/forms'
import { examplePayments } from '../../demo/example'
import { api, errorMessage } from '../../shared/api'
import type { Client, Order, Payment } from '../../shared/api'
import { amountInKopecks, dateInput, dateLabel, localDateInput, money } from '../../shared/format'
import { openFromRow } from '../../shared/rowClick'
import { PaymentStatus } from './Orders'

export function OrderActions({ order, saved }: { order: Order; saved: (message: string, restored: boolean) => Promise<void> }) {
  const archived = Boolean(order.archived_at)
  const path = `/obligations/${order.id}`
  return <RowActions label={`Действия с заказом ${order.title}`} archived={archived} toggleArchive={async () => {
    if (archived) await api<void>(`${path}/restore`, 'POST')
    else await api<void>(path, 'DELETE')
    await saved(archived ? 'Заказ восстановлен' : 'Заказ в архиве', archived)
  }} deletion={{
    confirmation: `Удалить заказ «${order.title}» навсегда? Его оплаты и напоминания тоже будут удалены.`,
    run: async () => {
      await api<void>(`${path}/permanent`, 'DELETE')
      await saved('Заказ удалён', false)
    },
  }} />
}

export function OrderForm({ order, clients, saved, createClient }: {
  order?: Order; clients: Client[]; saved: (message: string) => Promise<void>; createClient: () => void
}) {
  const { busy, error, run } = useAction()
  const available = clients.filter(client => !client.archived_at || client.id === order?.client_id)

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const form = new FormData(event.currentTarget)
    void run(async () => {
      await api<Order>(order ? `/obligations/${order.id}` : '/obligations', order ? 'PATCH' : 'POST', {
        client_id: Number(form.get('client')),
        title: String(form.get('title')).trim(),
        notes: String(form.get('notes')).trim(),
        amount_minor: amountInKopecks(String(form.get('amount'))),
        due_date: String(form.get('due')),
        currency: 'RUB',
      })
      await saved(order ? 'Заказ обновлён' : 'Заказ добавлен')
    })
  }

  if (!available.length) return <div className="form">
    <p>Добавьте клиента, чтобы связать с ним заказ.</p>
    <button className="button primary" type="button" onClick={createClient}><Plus size={18} /> Добавить клиента</button>
  </div>

  return <form className="form" onSubmit={submit}>
    <label>Название заказа<input name="title" defaultValue={order?.title} placeholder="Например, дизайн лендинга" maxLength={160} required /></label>
    <label>Клиент<span className="select-wrap"><select name="client" defaultValue={order?.client_id ?? ''} required><option value="" disabled>Выберите клиента</option>
      {available.map(client => <option value={client.id} key={client.id}>{client.name}</option>)}
    </select><ChevronDown size={16} aria-hidden="true" /></span></label>
    <div className="form-grid">
      <label>Сумма, ₽<input name="amount" inputMode="decimal" defaultValue={order ? String(order.amount_minor / 100) : ''} placeholder="30 000" required /></label>
      <label>Срок оплаты<input name="due" type="date" defaultValue={order?.due_date ?? dateInput(7)} required /></label>
    </div>
    <label>Примечания<textarea rows={3} name="notes" defaultValue={order?.notes} maxLength={2000} /></label>
    <FormError message={error} />
    <button className="button primary" disabled={busy}>{busy ? 'Сохранение…' : 'Сохранить заказ'}</button>
  </form>
}

export function OrderDetails({ order, example, saved, edit }: {
  order: Order; example: boolean; saved: (message: string, reopen?: number) => Promise<void>; edit: () => void
}) {
  const [payments, setPayments] = useState<Payment[]>(() => example ? examplePayments(order) : [])
  const [loading, setLoading] = useState(!example)
  const [loadError, setLoadError] = useState('')
  const [paymentVisible, showPayment] = useState(false)
  const [paymentToEdit, setPaymentToEdit] = useState<Payment | null>(null)
  const submission = useRef<{ amount: number; key: string } | null>(null)
  const paymentAction = useAction()
  const { busy, error, run, clearError } = paymentAction
  const canEditPayments = !example && !order.archived_at

  useEffect(() => {
    if (example) return
    let active = true
    api<Payment[]>(`/obligations/${order.id}/payments`)
      .then(items => { if (active) setPayments(items) })
      .catch(error => { if (active) setLoadError(errorMessage(error)) })
      .finally(() => { if (active) setLoading(false) })
    return () => { active = false }
  }, [order.id, example])

  function submitPayment(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const form = new FormData(event.currentTarget)
    void run(async () => {
      const amount = amountInKopecks(String(form.get('payment')))
      if (amount > order.balance_minor) throw new Error('Оплата превышает остаток по заказу.')
      if (submission.current?.amount !== amount) {
        const bytes = crypto.getRandomValues(new Uint8Array(16))
        const key = Array.from(bytes, byte => byte.toString(16).padStart(2, '0')).join('')
        submission.current = { amount, key }
      }
      await api<Payment>(`/obligations/${order.id}/payments`, 'POST', { amount_minor: amount }, submission.current.key)
      await saved('Оплата сохранена', order.id)
    })
  }

  return <div className="order-detail">
    <div className="detail-top"><span>{order.client_name}</span>{order.archived_at ? <span className="status archived">В архиве</span> : <PaymentStatus status={order.status} />}</div>
    <div className="detail-totals">
      <div><small>Сумма</small><strong>{money(order.amount_minor)}</strong></div>
      <div><small>Получено</small><strong>{money(order.paid_minor)}</strong></div>
      <div><small>Остаток</small><strong>{money(order.balance_minor)}</strong></div>
    </div>
    <p className="detail-date"><CalendarDays size={16} /> Срок оплаты {dateLabel(order.due_date)}</p>
    {order.notes && <section className="detail-notes"><h3>Примечания</h3><p>{order.notes}</p></section>}
    {!example && !order.archived_at && <div className="form-actions detail-actions">
      {order.balance_minor > 0 && !paymentVisible && <button className="button primary" type="button" disabled={busy} onClick={() => {
        clearError()
        setPaymentToEdit(null)
        showPayment(true)
      }}><Plus size={18} /> Добавить оплату</button>}
      <button className="button secondary" type="button" onClick={edit} disabled={busy}><Pencil size={16} /> Изменить</button>
    </div>}
    {paymentVisible && <form className="form payment-form" onSubmit={submitPayment}>
      <label>Сумма поступления, ₽<input name="payment" inputMode="decimal" placeholder={String(order.balance_minor / 100)} required /></label>
      <FormError message={error} />
      <button className="button primary" disabled={busy}>{busy ? 'Сохранение…' : 'Сохранить оплату'}</button>
    </form>}
    <section className="payment-history"><h3>История оплат</h3>
      {loading && <p className="muted">Загружаем оплаты…</p>}
      <FormError message={loadError} />
      {!loading && !loadError && (payments.length ? <ul>{payments.map(payment => {
        const selected = paymentToEdit?.id === payment.id

        function editPayment() {
          if (busy || selected) return
          clearError()
          showPayment(false)
          setPaymentToEdit(payment)
        }

        return <li key={payment.id} className={selected ? 'clickable-row payment-selected' : canEditPayments ? 'clickable-row' : undefined}
          onClick={canEditPayments ? event => openFromRow(event, editPayment) : undefined}>
          <Wallet size={16} /><span>{dateLabel(payment.paid_at)}</span><strong>{money(payment.amount_minor)}</strong>
          {canEditPayments && <button className="icon-button" type="button" title="Изменить оплату" disabled={busy} aria-current={selected || undefined}
            aria-label={`Изменить оплату на ${money(payment.amount_minor)} от ${dateLabel(payment.paid_at)}`} onClick={editPayment}><Pencil size={16} /></button>}
        </li>
      })}</ul> : <p className="muted">Поступлений пока нет.</p>)}
      {paymentToEdit && <PaymentEditForm key={paymentToEdit.id} payment={paymentToEdit} action={paymentAction}
        close={() => setPaymentToEdit(null)} saved={message => saved(message, order.id)} />}
    </section>
  </div>
}

function PaymentEditForm({ payment, action, close, saved }: {
  payment: Payment; action: ReturnType<typeof useAction>; close: () => void; saved: (message: string) => Promise<void>
}) {
  const [confirmDelete, setConfirmDelete] = useState(false)
  const { busy, error, run, clearError } = action
  const currentDate = localDateInput(new Date(payment.paid_at))
  const path = `/obligations/${payment.obligation_id}/payments/${payment.id}`

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (confirmDelete) return
    const form = new FormData(event.currentTarget)
    void run(async () => {
      const date = String(form.get('date'))
      const amount = amountInKopecks(String(form.get('amount')))
      if (date === currentDate && amount === payment.amount_minor) {
        close()
        return
      }
      // Передаём только изменённые поля, чтобы сохранить исходное время оплаты.
      const changes: { amount_minor?: number; paid_at?: string } = {}
      if (amount !== payment.amount_minor) changes.amount_minor = amount
      if (date !== currentDate) changes.paid_at = new Date(`${date}T12:00:00`).toISOString()
      await api<Payment>(path, 'PATCH', changes)
      await saved('Оплата обновлена')
    })
  }

  function removePayment() {
    if (!confirmDelete) {
      clearError()
      setConfirmDelete(true)
      return
    }
    void run(async () => {
      await api<void>(path, 'DELETE')
      await saved('Запись об оплате удалена')
    })
  }

  function cancel() {
    clearError()
    if (confirmDelete) setConfirmDelete(false)
    else close()
  }

  return <form className="form payment-form" onSubmit={submit} aria-label="Редактирование оплаты">
    <div className="form-grid">
      <label>Сумма оплаты, ₽<input name="amount" inputMode="decimal" defaultValue={String(payment.amount_minor / 100)} disabled={busy || confirmDelete} required /></label>
      <label>Дата оплаты<input name="date" type="date" defaultValue={currentDate} max="9999-12-31" disabled={busy || confirmDelete} required /></label>
    </div>
    <FormError message={error} />
    {confirmDelete && <p className="payment-delete-confirmation" role="status">Удалить оплату на {money(payment.amount_minor)} от {dateLabel(payment.paid_at)}?</p>}
    <div className="form-actions payment-edit-actions">
      <button className="button warning" type="button" disabled={busy} onClick={removePayment}>
        <Trash2 size={16} aria-hidden="true" /> {confirmDelete ? (busy ? 'Удаление…' : 'Подтвердить удаление') : 'Удалить запись'}
      </button>
      <button className="button secondary" type="button" disabled={busy} onClick={cancel}>Отмена</button>
      {!confirmDelete && <button className="button primary" disabled={busy}>{busy ? 'Сохранение…' : 'Сохранить изменения'}</button>}
    </div>
  </form>
}
