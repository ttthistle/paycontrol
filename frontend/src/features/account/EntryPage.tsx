import { ArrowUpRight, Wallet } from 'lucide-react'
import type { User } from '../../shared/api'
import { AuthForm } from './AccountForms'
import './entry.css'

export function EntryPage({ ready, signedIn, notice }: { ready: boolean; signedIn: (user: User) => void; notice: string }) {
  return <main className="entry">
    <div className="entry-visual">
      <div className="entry-brand"><span className="brand-icon"><Wallet size={23} strokeWidth={2.2} /></span>PayControl</div>
      <p>Учёт оплат<br /> по заказам</p>
    </div>
    <div className="entry-panel">
      <a className="entry-demo" href="/demo">Посмотреть демо <ArrowUpRight size={17} aria-hidden="true" /></a>
      <div className="entry-content">
        {notice && <p className="entry-notice" role="status">{notice}</p>}
        {ready ? <AuthForm signedIn={signedIn} /> : <p className="loading" role="status">Проверяем вход…</p>}
      </div>
    </div>
  </main>
}
