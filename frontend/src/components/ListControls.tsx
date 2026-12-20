import { Bell, FileText, UsersRound } from 'lucide-react'
import { initials } from '../shared/format'

export function Avatar({ name, tone = 0 }: { name: string; tone?: number }) {
  return <span className={`avatar tone-${tone % 6}`} aria-hidden="true">{initials(name)}</span>
}

export function RowNotes({ text }: { text: string }) {
  if (!text) return null
  const [firstLine] = text.split('\n', 1)
  const preview = Array.from(firstLine).slice(0, 120).join('').trimEnd()

  if (preview === text) return <p className="row-notes">{text}</p>

  return <details className="row-notes">
    <summary>
      <span className="row-notes-preview">{preview}…</span>
      <span className="row-notes-collapse">Свернуть примечание</span>
    </summary>
    <p>{text}</p>
  </details>
}

export function ArchiveTabs({ label, archive, showArchive }: { label: string; archive: boolean; showArchive: (value: boolean) => void }) {
  return <div className="tabs" role="group" aria-label={label}>
    <button type="button" className={archive ? '' : 'selected'} aria-pressed={!archive} onClick={() => showArchive(false)}>Активные</button>
    <button type="button" className={archive ? 'selected' : ''} aria-pressed={archive} onClick={() => showArchive(true)}>Архив</button>
  </div>
}

export function EmptyState({ icon, title, text }: { icon: 'orders' | 'clients' | 'reminders'; title: string; text: string }) {
  const Icon = icon === 'orders' ? FileText : icon === 'clients' ? UsersRound : Bell
  return <div className="empty"><span className="metric-icon green"><Icon size={22} /></span><h3>{title}</h3><p>{text}</p></div>
}
