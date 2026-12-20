import { AlertCircle, Archive, CalendarDays, ChevronDown, Clock3, Search, Wallet } from 'lucide-react'
import { useState } from 'react'
import type { ReactNode } from 'react'
import { ArchiveTabs, Avatar, EmptyState, RowNotes } from '../../components/ListControls'
import type { Client, Order, OrderStatus } from '../../shared/api'
import { dateLabel, money, statusLabels } from '../../shared/format'
import { openFromRow } from '../../shared/rowClick'

export function PaymentStatus({ status }: { status: OrderStatus }) {
  return <span className={`status ${status}`}><span />{statusLabels[status]}</span>
}

export function Summary({ orders }: { orders: Order[] }) {
  const active = orders.filter(order => !order.archived_at)
  const expected = active.filter(order => order.status === 'expected')
  const overdue = active.filter(order => order.status === 'overdue')
  const metrics = [
    { title: 'Получено', value: active.reduce((total, order) => total + order.paid_minor, 0), icon: Wallet, tone: 'green', label: 'Все поступления' },
    { title: 'Ожидается', value: expected.reduce((total, order) => total + order.balance_minor, 0), icon: Clock3, tone: 'blue', label: `Заказов в ожидании: ${expected.length}` },
    { title: 'Просрочено', value: overdue.reduce((total, order) => total + order.balance_minor, 0), icon: AlertCircle, tone: 'amber', label: `Просроченных заказов: ${overdue.length}` },
  ]

  return <section className="metrics" aria-label="Сводка оплат">
    {metrics.map(({ title, value, icon: Icon, tone, label }) => <article className="metric" key={title}>
      <div className="metric-top"><h2>{title}</h2><span className={`metric-icon ${tone}`}><Icon size={18} /></span></div>
      <strong>{money(value)}</strong>
      <p>{label}</p>
    </article>)}
  </section>
}

const filters: { value: 'all' | OrderStatus; label: string }[] = [
  { value: 'all', label: 'Все' }, { value: 'expected', label: 'Ожидаются' },
  { value: 'overdue', label: 'Просрочены' }, { value: 'paid', label: 'Оплачены' },
]

export function Orders({ orders, clients, openOrder, overview, archive, showArchive, renderActions }: {
  orders: Order[]; clients: Client[]; openOrder: (order: Order) => void; overview: boolean
  archive: boolean; showArchive: (value: boolean) => void; renderActions?: (order: Order) => ReactNode
}) {
  const [filter, setFilter] = useState<'all' | OrderStatus>('all')
  const [search, setSearch] = useState('')
  const [client, setClient] = useState('')
  const query = search.trim().toLocaleLowerCase('ru')
  const entries = orders.filter(order => Boolean(order.archived_at) === archive)
  const visible = entries.filter(order =>
    (filter === 'all' || order.status === filter) &&
    (!client || order.client_id === Number(client)) &&
    `${order.title} ${order.client_name}`.toLocaleLowerCase('ru').includes(query),
  )
  const statusFilters = <div className="tabs" role="group" aria-label="Статус заказа">
    {filters.map(item => <button type="button" className={filter === item.value ? 'selected' : ''} aria-pressed={filter === item.value}
      key={item.value} onClick={() => setFilter(item.value)}>{item.label}</button>)}
  </div>

  return <section className="panel orders-panel" aria-labelledby="orders-title">
    <div className="panel-heading">
      <div><h2 id="orders-title">{overview ? 'Заказы' : 'Список заказов'}</h2><p>Сроки и оплата по каждому заказу</p></div>
      <span className="count-label">{visible.length} из {entries.length}</span>
    </div>
    <div className="table-tools">
      {overview ? statusFilters : <ArchiveTabs label="Список заказов" archive={archive} showArchive={showArchive} />}
      <label className="search-box"><Search size={17} /><input type="search" value={search} onChange={event => setSearch(event.target.value)} placeholder="Поиск по заказам" aria-label="Поиск по заказам" /></label>
    </div>
    {!overview && <div className="table-tools extra-filters">
      {statusFilters}
      <label className="select-wrap"><select aria-label="Фильтр по клиенту" value={client} onChange={event => setClient(event.target.value)}>
        <option value="">Все клиенты</option>{clients.map(item => <option value={item.id} key={item.id}>{item.name}</option>)}
      </select><ChevronDown size={16} aria-hidden="true" /></label>
    </div>}
    {visible.length > 0 ? <div className="table-scroll">
      <table>
        <thead><tr><th>Заказ</th><th>Срок оплаты</th><th className="number">Сумма</th><th className="number">Остаток</th><th>Статус</th>{renderActions && <th><span className="visually-hidden">Действия</span></th>}</tr></thead>
        <tbody>{visible.map(order => <tr key={order.id} className="clickable-row" onClick={event => openFromRow(event, () => openOrder(order))}>
          <td><button className="order-link" type="button" onClick={() => openOrder(order)}>
            <Avatar name={order.client_name} tone={order.client_id} />
            <span><strong>{order.title}</strong><small>{order.client_name}</small></span>
          </button><RowNotes text={order.notes} /></td>
          <td className={order.status === 'overdue' ? 'due overdue-text' : 'due'}><CalendarDays size={14} />{dateLabel(order.due_date)}</td>
          <td className="number">{money(order.amount_minor)}</td>
          <td className={`number balance ${order.balance_minor ? '' : 'muted'}`}>{money(order.balance_minor)}</td>
          <td>{order.archived_at ? <span className="status archived"><Archive size={12} /> В архиве</span> : <PaymentStatus status={order.status} />}</td>
          {renderActions && <td>{renderActions(order)}</td>}
        </tr>)}</tbody>
      </table>
    </div> : <EmptyState icon="orders" title={entries.length ? 'Заказы не найдены' : archive ? 'Архив пуст' : 'Нет активных заказов'}
      text={entries.length ? 'Попробуйте изменить поиск или фильтр.' : archive ? 'Здесь появятся архивные заказы.' : 'Создайте новый заказ.'} />}
  </section>
}
