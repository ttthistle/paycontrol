import { Search } from 'lucide-react'
import { useState } from 'react'
import type { FormEvent, ReactNode } from 'react'
import { ArchiveTabs, Avatar, EmptyState, RowNotes } from '../../components/ListControls'
import { RowActions } from '../../components/RowActions'
import { FormError, useAction } from '../../components/forms'
import { api } from '../../shared/api'
import type { Client, Order } from '../../shared/api'
import { clientContacts, formatClientPhone } from '../../shared/format'
import { openFromRow } from '../../shared/rowClick'

export function Clients({ clients, orders, archive, showArchive, openClient, renderActions }: {
  clients: Client[]; orders: Order[]; archive: boolean; showArchive: (value: boolean) => void
  openClient: (client: Client) => void; renderActions?: (client: Client) => ReactNode
}) {
  const [search, setSearch] = useState('')
  const entries = clients.filter(client => Boolean(client.archived_at) === archive)
  const query = search.trim().toLocaleLowerCase('ru')
  const visible = entries.filter(client =>
    [client.name, ...clientContacts(client)].join(' ').toLocaleLowerCase('ru').includes(query))
  return <section className="panel" aria-labelledby="clients-title">
    <div className="panel-heading"><div><h2 id="clients-title">Список клиентов</h2><p>Контакты и связанные заказы</p></div><span className="count-label">{visible.length}</span></div>
    <div className="table-tools">
      <ArchiveTabs label="Список клиентов" archive={archive} showArchive={showArchive} />
      <label className="search-box"><Search size={17} /><input type="search" placeholder="Поиск по клиентам" aria-label="Поиск по клиентам" value={search} onChange={event => setSearch(event.target.value)} /></label>
    </div>
    {visible.length > 0 ? <div className="table-scroll"><table className="client-table">
      <thead><tr><th>Клиент</th><th>Контакты</th><th>Заказы</th>{renderActions && <th><span className="visually-hidden">Действия</span></th>}</tr></thead>
      <tbody>{visible.map(client => <tr key={client.id} className="clickable-row" onClick={event => openFromRow(event, () => openClient(client))}>
        <td><button className="order-link" type="button" onClick={() => openClient(client)}><Avatar name={client.name} tone={client.id} />
          <span><strong>{client.name}</strong>{client.archived_at && <small>В архиве</small>}</span>
        </button><RowNotes text={client.notes} /></td>
        <td className="client-contact">{clientContacts(client).join('\n') || '—'}</td>
        <td>{orders.filter(order => order.client_id === client.id && !order.archived_at).length}</td>
        {renderActions && <td>{renderActions(client)}</td>}
      </tr>)}</tbody>
    </table></div> : <EmptyState icon="clients" title={entries.length ? 'Клиенты не найдены' : archive ? 'Архив пуст' : 'Нет активных клиентов'}
      text={entries.length ? 'Попробуйте изменить поиск.' : archive ? 'Здесь появятся архивные клиенты.' : 'Добавьте нового клиента или восстановите его из архива.'} />}
  </section>
}

export function ClientForm({ client, saved }: { client?: Client; saved: (message: string) => Promise<void> }) {
  const { busy, error, run } = useAction()
  const [phone, setPhone] = useState(() => formatClientPhone(client?.phone ?? ''))

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const form = new FormData(event.currentTarget)
    void run(async () => {
      await api<Client>(client ? `/clients/${client.id}` : '/clients', client ? 'PATCH' : 'POST', {
        name: String(form.get('name')).trim(),
        phone: String(form.get('phone')).trim(),
        email: String(form.get('email')).trim(),
        notes: String(form.get('notes')).trim(),
        ...(form.has('contacts') && { contacts: String(form.get('contacts')).trim() }),
      })
      await saved(client ? 'Клиент обновлён' : 'Клиент добавлен')
    })
  }

  return <form className="form" onSubmit={submit}>
    <label>Имя или название<input name="name" placeholder="Например, Студия Форма" defaultValue={client?.name} required maxLength={120} /></label>
    <div className="form-grid client-contact-fields">
      <label>Телефон<input type="tel" name="phone" placeholder="+7 (900) 000-00-00" value={phone} maxLength={50} onChange={event => {
        const input = event.currentTarget
        const value = input.value
        const formatted = formatClientPhone(value)
        const caret = input.selectionStart ?? value.length
        setPhone(formatted)
        if (formatted === value || caret === value.length) return

        // Сохраняем положение курсора относительно цифр при правке в середине номера.
        const inputDigits = [...value.matchAll(/\d/g)]
        const formattedDigits = [...formatted.matchAll(/\d/g)]
        const digitsBefore = inputDigits.filter(digit => digit.index < caret).length
        const addedDigits = Math.max(0, formattedDigits.length - inputDigits.length)
        const previousDigit = formattedDigits[digitsBefore + addedDigits - 1]
        const nextCaret = previousDigit ? previousDigit.index + 1 : 0
        requestAnimationFrame(() => {
          if (document.activeElement === input && input.value === formatted) input.setSelectionRange(nextCaret, nextCaret)
        })
      }} /></label>
      <label>Электронная почта<input type="email" name="email" placeholder="name@example.com" defaultValue={client?.email} maxLength={254} /></label>
    </div>
    {client?.contacts && <label>Дополнительные контакты<textarea rows={2} name="contacts" defaultValue={client.contacts} maxLength={500} /></label>}
    <label>Примечания<textarea rows={3} name="notes" defaultValue={client?.notes} maxLength={2000} /></label>
    <FormError message={error} />
    <div className="form-actions">
      <button className="button primary" disabled={busy}>{busy ? 'Сохранение…' : 'Сохранить клиента'}</button>
    </div>
  </form>
}

export function ClientActions({ client, saved }: { client: Client; saved: (message: string, restored?: boolean) => Promise<void> }) {
  const archived = Boolean(client.archived_at)
  return <RowActions label={`Действия с клиентом ${client.name}`} archived={archived} toggleArchive={async () => {
    await api<Client>(`/clients/${client.id}`, 'PATCH', { archived: !archived })
    await saved(archived ? 'Клиент восстановлен' : 'Клиент в архиве', archived)
  }} deletion={{
    confirmation: `Удалить клиента «${client.name}» навсегда?`,
    run: async () => {
      await api<void>(`/clients/${client.id}`, 'DELETE')
      await saved('Клиент удалён')
    },
  }} />
}
