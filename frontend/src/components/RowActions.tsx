import { Archive, ArchiveRestore, Ellipsis, Trash2 } from 'lucide-react'
import { useEffect, useId, useRef, useState } from 'react'
import { FormError, useAction } from './forms'

export function RowActions({ label, archived, toggleArchive, deletion }: {
  label: string
  archived: boolean
  toggleArchive: () => Promise<void>
  deletion?: { confirmation: string; run: () => Promise<void> }
}) {
  const { busy, error, run, clearError } = useAction()
  const [confirmDelete, setConfirmDelete] = useState(false)
  const [open, setOpen] = useState(false)
  const [position, setPosition] = useState<{ left: number; top?: number; bottom?: number; maxHeight: number }>()
  const id = useId()
  const menu = useRef<HTMLDivElement>(null)

  function perform(action: () => Promise<void>) {
    void run(async () => {
      await action()
      if (menu.current?.matches(':popover-open')) menu.current.hidePopover()
    })
  }

  useEffect(() => {
    if (!open) return
    // При прокрутке таблицы меню закрывается вместе с уходящей строкой.
    function dismiss(event: Event) {
      if (event.target instanceof Node && menu.current?.contains(event.target)) return
      if (menu.current?.matches(':popover-open')) menu.current.hidePopover()
    }
    window.addEventListener('scroll', dismiss, true)
    window.addEventListener('resize', dismiss)
    return () => {
      window.removeEventListener('scroll', dismiss, true)
      window.removeEventListener('resize', dismiss)
    }
  }, [open])

  const ArchiveIcon = archived ? ArchiveRestore : Archive

  return <>
    <button className="icon-button row-button" type="button" title={label} aria-label={label}
      popoverTarget={id} aria-expanded={open} onClick={event => {
        const anchor = event.currentTarget.getBoundingClientRect()
        const left = Math.max(8, Math.min(anchor.right - 220, document.documentElement.clientWidth - 228))
        const below = window.innerHeight - anchor.bottom
        const above = anchor.top
        setPosition(below >= 180 || below >= above
          ? { left, top: anchor.bottom + 5, maxHeight: below - 13 }
          : { left, bottom: window.innerHeight - anchor.top + 5, maxHeight: above - 13 })
      }}><Ellipsis size={19} /></button>
    <div className="row-menu" id={id} ref={menu} popover="auto" style={position} role="group" aria-label={label}
      onToggle={event => {
        const visible = event.newState === 'open'
        setOpen(visible)
        if (!visible) { setConfirmDelete(false); clearError() }
      }}>
      {confirmDelete && deletion ? <>
        <p>{deletion.confirmation}</p>
        <div className="row-menu-confirm">
          <button className="button secondary" type="button" disabled={busy} onClick={() => { setConfirmDelete(false); clearError() }}>Отмена</button>
          <button className="button warning" type="button" disabled={busy} onClick={() => perform(deletion.run)}>Удалить</button>
        </div>
      </> : <>
        <button className="row-menu-item" type="button" disabled={busy} onClick={() => perform(toggleArchive)}>
          <ArchiveIcon size={16} /> {archived ? 'Восстановить' : 'В архив'}
        </button>
        {deletion && <button className="row-menu-item danger" type="button" disabled={busy} onClick={() => setConfirmDelete(true)}><Trash2 size={16} /> Удалить</button>}
      </>}
      <FormError message={error} />
    </div>
  </>
}
