import { Bell, Check } from 'lucide-react'
import { EmptyState } from '../../components/ListControls'
import type { Order, Reminder } from '../../shared/api'
import { dateLabel } from '../../shared/format'

const reminderLabels: Record<string, string> = {
  pending: 'В очереди', sending: 'Отправляется', sent: 'Отправлено', failed: 'Ошибка',
  uncertain: 'Проверяется', skipped: 'Пропущено',
}

export function Reminders({ reminders, orders, enabled, changeSetting, pending }: {
  reminders: Reminder[]; orders: Order[]; enabled: boolean; changeSetting?: () => void; pending: boolean
}) {
  return <>
    {changeSetting && <ReminderSettings enabled={enabled} changeSetting={changeSetting} pending={pending} />}
    <section className="panel" aria-labelledby="reminders-title">
      <div className="panel-heading"><div><h2 id="reminders-title">Журнал напоминаний</h2><p>События по срокам оплаты</p></div></div>
      {reminders.length ? <ul className="activity">{reminders.map(item => {
        const order = orders.find(record => record.id === item.obligation_id)
        return <li key={item.id}>
          <span className="metric-icon amber"><Bell size={17} /></span>
          <div><strong>{order?.title ?? `Заказ №${item.obligation_id}`}</strong><small>{item.type === 'overdue' ? 'Оплата просрочена' : 'Скоро срок оплаты'} · {dateLabel(item.scheduled_at)}</small></div>
          <span className="status paid">{item.status === 'sent' && <Check size={13} />}{item.status === 'sent' && item.delivery_mode === 'log' ? 'Тестовое' : reminderLabels[item.status] ?? item.status}</span>
        </li>
      })}</ul> : <EmptyState icon="reminders" title="Напоминаний пока нет" text="Записи появятся здесь после проверки сроков оплаты." />}
    </section>
  </>
}

export function ReminderSettings({ enabled, changeSetting, pending }: {
  enabled: boolean; changeSetting: () => void; pending: boolean
}) {
  return <section className="panel settings-panel" aria-label="Настройка напоминаний">
    <span className="metric-icon green"><Bell size={20} /></span>
    <div><h2>Напоминания об оплате</h2><p>За день до срока и при появлении просрочки</p></div>
    <button className="switch" type="button" role="switch" aria-label="Напоминания об оплате" aria-checked={enabled} disabled={pending} onClick={changeSetting} />
  </section>
}
