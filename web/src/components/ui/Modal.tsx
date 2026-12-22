import { useLayoutEffect, useRef, type ReactNode } from 'react'

// Native modality keeps keyboard focus in the dialog and returns it to the
// triggering control. Escape and backdrop clicks use the same guarded close.
export function Modal({
  children,
  label,
  onClose,
  className = 'dialog',
  pending = false,
}: {
  children: ReactNode
  label: string
  onClose: () => void
  className?: string
  pending?: boolean
}) {
  const ref = useRef<HTMLDialogElement>(null)
  useLayoutEffect(() => {
    const dialog = ref.current!
    dialog.showModal()
    const initial = dialog.querySelector<HTMLElement>('[data-initial-focus]')
    initial?.focus()
    return () => dialog.close()
  }, [])
  return (
    <dialog
      ref={ref}
      className={className}
      role="dialog"
      aria-modal="true"
      aria-label={label}
      onCancel={(e) => {
        e.preventDefault()
        if (!pending) onClose()
      }}
      onClick={(e) => {
        if (pending || e.target !== e.currentTarget) return
        const box = e.currentTarget.getBoundingClientRect()
        if (
          e.clientX < box.left ||
          e.clientX > box.right ||
          e.clientY < box.top ||
          e.clientY > box.bottom
        )
          onClose()
      }}
    >
      {children}
    </dialog>
  )
}
