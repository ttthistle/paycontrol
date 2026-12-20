import type { MouseEvent } from 'react'

export function openFromRow(event: MouseEvent<HTMLElement>, open: () => void) {
  const { target, currentTarget } = event
  // Элементы управления внутри строки выполняют своё действие.
  if (event.defaultPrevented || !(target instanceof Element) || target.closest('button, a, details, [popover]')) return

  const selection = window.getSelection()
  if (selection?.anchorNode && !selection.isCollapsed && currentTarget.contains(selection.anchorNode)) return

  // После закрытия карточки браузер сможет вернуть фокус к кнопке строки.
  currentTarget.querySelector<HTMLButtonElement>('button')?.focus({ preventScroll: true })
  open()
}
