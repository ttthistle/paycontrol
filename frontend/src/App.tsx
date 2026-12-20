import { AlertCircle, ArrowRight, Bell, Check, FileText, LayoutDashboard, LogOut, Plus, UserRound, UsersRound, Wallet } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { Dialog } from './components/Dialog'
import { Avatar } from './components/ListControls'
import { exampleClients, exampleOrders, exampleReminders } from './demo/example'
import { ProfileForm } from './features/account/AccountForms'
import { EntryPage } from './features/account/EntryPage'
import { ClientActions, ClientForm, Clients } from './features/clients/Clients'
import { OrderActions, OrderDetails, OrderForm } from './features/orders/OrderForms'
import { Orders, Summary } from './features/orders/Orders'
import { Reminders, ReminderSettings } from './features/reminders/Reminders'
import { api, errorMessage } from './shared/api'
import type { Client, Order, Reminder, User } from './shared/api'
import { clientContacts } from './shared/format'

const pages = {
  overview: { name: 'Обзор', title: 'Обзор оплат', description: 'Следите за поступлениями, сроками и задолженностью.', icon: LayoutDashboard },
  orders: { name: 'Заказы', title: 'Заказы', description: 'Суммы, сроки оплаты и история поступлений.', icon: FileText },
  clients: { name: 'Клиенты', title: 'Клиенты', description: 'Контакты клиентов и их заказы в одном месте.', icon: UsersRound },
  reminders: { name: 'Напоминания', title: 'Напоминания', description: 'Настройте напоминания и проверяйте журнал.', icon: Bell },
  workspace: { name: 'Рабочее пространство', title: 'Рабочее пространство', description: 'Выберите раздел PayControl.', icon: Wallet },
  profile: { name: 'Личный кабинет', title: 'Личный кабинет', description: 'Имя и настройки аккаунта.', icon: UserRound },
} as const

type Page = keyof typeof pages
const navigationPages = ['overview', 'orders', 'clients', 'reminders'] as const
type Data = { clients: Client[]; orders: Order[]; reminders: Reminder[] }
type DialogState =
  | { kind: 'client'; client?: Client }
  | { kind: 'edit-order'; order?: Order }
  | { kind: 'order'; order: Order }

const emptyData: Data = { clients: [], orders: [], reminders: [] }
const previewData: Data = { clients: exampleClients, orders: exampleOrders, reminders: exampleReminders }
const example = window.location.pathname.replace(/\/$/, '') === '/demo'

export default function App() {
  const [page, setPage] = useState<Page>('overview')
  const [user, setUser] = useState<User | null>(null)
  const [sessionReady, setSessionReady] = useState(false)
  const [clientArchive, setClientArchive] = useState(false)
  const [orderArchive, setOrderArchive] = useState(false)
  const [data, setData] = useState<Data>(emptyData)
  const [dialog, setDialog] = useState<DialogState | null>(null)
  const [loading, setLoading] = useState(false)
  const [actionPending, setActionPending] = useState(false)
  const [notice, setNotice] = useState('')
  const [pageError, setPageError] = useState('')
  const [dialogVersion, setDialogVersion] = useState(0)
  const activeAccount = useRef<number | null>(null)
  const latestLoad = useRef(0)
  const current = example ? previewData : data
  const section = pages[page]
  const accountName = user?.display_name || user?.email

  useEffect(() => {
    if (example) return
    let active = true
    api<User>('/me').then(account => {
      if (active && activeAccount.current === null) openAccount(account)
    }).catch(() => {
      // Если сессии нет, показываем форму. Она выведет ошибку, если API недоступно.
    }).finally(() => {
      if (active) setSessionReady(true)
    })
    return () => { active = false }
  }, [])

  useEffect(() => {
    if (!notice) return
    const timer = window.setTimeout(() => setNotice(''), 3500)
    return () => window.clearTimeout(timer)
  }, [notice])

  function openAccount(account: User) {
    activeAccount.current = account.id
    setData(emptyData)
    setUser(account)
    setNotice('')
    setClientArchive(false)
    setOrderArchive(false)
    setPage('overview')
    setDialog(null)
    void loadData(account.id)
  }

  async function loadData(userID: number): Promise<Data | null> {
    const load = ++latestLoad.current
    setLoading(true)
    setPageError('')
    try {
      const [clients, orders, reminders] = await Promise.all([
        api<Client[]>('/clients?include_archived=true'),
        api<Order[]>('/obligations?include_archived=true'),
        api<Reminder[]>('/reminders'),
      ])
      if (activeAccount.current !== userID || latestLoad.current !== load) return null
      const result = { clients, orders, reminders }
      setData(result)
      return result
    } catch (error) {
      if (activeAccount.current === userID && latestLoad.current === load) setPageError(errorMessage(error))
      return null
    } finally {
      if (activeAccount.current === userID && latestLoad.current === load) setLoading(false)
    }
  }

  function addOrder() { setDialog({ kind: 'edit-order' }) }
  function addClient() { setDialog({ kind: 'client' }) }

  async function refreshAfterAction(message: string) {
    setNotice(message)
    if (user) await loadData(user.id)
  }

  async function saved(message: string, reopen?: number) {
    setDialog(null)
    setNotice(message)
    if (!user) return
    const result = await loadData(user.id)
    const order = result?.orders.find(item => item.id === reopen)
    if (reopen && order) {
      setDialogVersion(value => value + 1)
      setDialog({ kind: 'order', order })
    }
  }

  async function logout() {
    setActionPending(true)
    setPageError('')
    try {
      await api('/auth/logout', 'POST')
      activeAccount.current = null
      setUser(null)
      setData(emptyData)
      setClientArchive(false)
      setOrderArchive(false)
      setPage('overview')
      setLoading(false)
      setNotice('Вы вышли из аккаунта')
    } catch (error) { setPageError(errorMessage(error)) }
    finally { setActionPending(false) }
  }

  async function changeReminders() {
    if (!user) return
    setActionPending(true)
    setPageError('')
    try {
      const updated = await api<User>('/me', 'PATCH', { reminders_enabled: !user.reminders_enabled })
      setUser(current => current?.id === updated.id ? { ...current, reminders_enabled: updated.reminders_enabled } : current)
      setNotice(updated.reminders_enabled ? 'Напоминания включены' : 'Напоминания выключены')
    } catch (error) { setPageError(errorMessage(error)) }
    finally { setActionPending(false) }
  }

  if (!example && !user) return <EntryPage ready={sessionReady} signedIn={openAccount} notice={notice} />

  return <div className="shell">
    <aside className="sidebar">
      <button className="brand" type="button" aria-label="PayControl, рабочее пространство" onClick={() => setPage('workspace')}>
        <span className="brand-icon"><Wallet size={23} strokeWidth={2.2} /></span><span>Pay<span>Control</span></span>
      </button>
      <nav className="navigation" aria-label="Разделы PayControl">
        {navigationPages.map(key => {
          const Icon = pages[key].icon
          return <button key={key} type="button" className={page === key ? 'active' : ''} aria-current={page === key ? 'page' : undefined} onClick={() => setPage(key)}>
            <Icon size={20} /> <span>{pages[key].name}</span>
          </button>
        })}
      </nav>
      {user && <div className="sidebar-bottom">
        <span className="account-avatar">{accountName ? accountName[0].toUpperCase() : 'Г'}</span>
        <button className="account-name account-link" type="button" onClick={() => setPage('profile')}>
          <strong>{accountName}</strong><small>Личный кабинет</small>
        </button>
        <button className="icon-button" type="button" title="Выйти" aria-label="Выйти из аккаунта"
          disabled={actionPending} onClick={() => void logout()}><LogOut size={18} /></button>
      </div>}
    </aside>

    <div className="work-area">
      <header className="topbar">
        <div className="breadcrumbs">{page !== 'workspace' && <>
          <button type="button" onClick={() => setPage('workspace')}>Рабочее пространство</button><span aria-hidden="true">/</span>
        </>}<strong>{section.name}</strong></div>
        {example ? <div className="top-actions"><span className="preview-label">Демо</span>
          <a className="button secondary sign-in" href="/">К регистрации</a>
        </div> : user && <button className="top-email account-link" type="button" aria-label="Открыть личный кабинет" onClick={() => setPage('profile')}>
          <Avatar name={accountName ?? user.email} tone={0} /><span>{accountName}</span>
        </button>}
      </header>

      <main className="content">
        <section className={`page-heading ${page === 'overview' ? 'dashboard-heading' : ''}`}>
          <div><h1>{section.title}</h1><p>{section.description}</p></div>
          {user && page === 'clients' && <button className="button primary" type="button" onClick={addClient}><Plus size={19} /> Новый клиент</button>}
          {user && (page === 'overview' || page === 'orders') && <button className="button primary" type="button" onClick={addOrder}><Plus size={19} /> Новый заказ</button>}
        </section>

        {pageError && <div className="error page-error" role="alert"><AlertCircle size={18} />{pageError}
          {user && <button className="text-button" type="button" onClick={() => void loadData(user.id)}>Повторить</button>}
        </div>}
        {loading && <p className="loading" role="status">Загружаем данные…</p>}

        {page === 'overview' && <Summary orders={current.orders} />}
        {(page === 'overview' || page === 'orders') && <Orders key={page} orders={current.orders} clients={current.clients}
          overview={page === 'overview'} archive={page === 'orders' && orderArchive} showArchive={setOrderArchive}
          openOrder={order => setDialog({ kind: 'order', order })}
          renderActions={user ? order => <OrderActions order={order} saved={(message, restored) => {
            if (restored) setOrderArchive(false)
            return refreshAfterAction(message)
          }} /> : undefined} />}
        {page === 'clients' && <Clients clients={current.clients} orders={current.orders} archive={clientArchive} showArchive={setClientArchive}
          openClient={client => setDialog({ kind: 'client', client })}
          renderActions={user ? client => <ClientActions client={client} saved={(message, restored) => {
            if (restored) setClientArchive(false)
            return refreshAfterAction(message)
          }} /> : undefined} />}
        {page === 'reminders' && <Reminders reminders={current.reminders} orders={current.orders} enabled={user?.reminders_enabled ?? false}
          pending={actionPending} changeSetting={user ? () => void changeReminders() : undefined} />}
        {page === 'workspace' && <div className="workspace-grid">
          {(user ? [...navigationPages, 'profile' as const] : navigationPages).map(key => {
            const { icon: Icon, name, description } = pages[key]
            return <button className="panel workspace-link" type="button" key={key} onClick={() => setPage(key)}>
              <span className="metric-icon green"><Icon size={20} /></span>
              <span><strong>{name}</strong><small>{description}</small></span>
              <ArrowRight size={17} aria-hidden="true" />
            </button>
          })}
        </div>}
        {page === 'profile' && user && <div className="profile-content">
          <ProfileForm key={user.id} user={user} saved={updated => {
            setUser(current => current?.id === updated.id ? { ...current, display_name: updated.display_name } : current)
            setNotice('Профиль сохранён')
          }} />
          <ReminderSettings enabled={user.reminders_enabled} pending={actionPending} changeSetting={() => void changeReminders()} />
        </div>}
      </main>
    </div>

    {dialog?.kind === 'client' && <Dialog key={`client-${dialog.client?.id ?? 'new'}`} title={dialog.client?.name ?? 'Новый клиент'} close={() => setDialog(null)}>
      {example ? <p className="client-contact">{dialog.client && clientContacts(dialog.client).join('\n') || 'Контакты не указаны.'}</p>
        : <ClientForm client={dialog.client} saved={saved} />}
    </Dialog>}
    {dialog?.kind === 'edit-order' && <Dialog key={`edit-${dialog.order?.id ?? 'new'}`} title={dialog.order ? 'Изменить заказ' : 'Новый заказ'} close={() => setDialog(null)}>
      <OrderForm order={dialog.order} clients={current.clients} saved={saved} createClient={addClient} />
    </Dialog>}
    {dialog?.kind === 'order' && <Dialog key={`order-${dialog.order.id}-${dialogVersion}`} title={dialog.order.title} close={() => setDialog(null)}>
      <OrderDetails order={dialog.order} example={example} saved={saved} edit={() => setDialog({ kind: 'edit-order', order: dialog.order })} />
    </Dialog>}
    {notice && <div className="toast" role="status"><Check size={18} />{notice}</div>}
  </div>
}
