import { Modal } from './Modal'
import { AlertTriangle, X } from 'lucide-react'

export function ConfirmDialog({
  title,
  description,
  confirmLabel = '确认',
  pending = false,
  onConfirm,
  onClose,
}: {
  title: string
  description: string
  confirmLabel?: string
  pending?: boolean
  onConfirm: () => void
  onClose: () => void
}) {
  return (
    <Modal label={title} className="dialog dialog-small" onClose={onClose} pending={pending}>
      <div className="dialog-head">
        <div className="dialog-title">
          <span className="dialog-icon dialog-icon-danger">
            <AlertTriangle size={17} />
          </span>
          <h2 id="confirm-title">{title}</h2>
        </div>
        <button className="icon-button" aria-label="关闭" disabled={pending} onClick={onClose}>
          <X size={17} />
        </button>
      </div>
      <p className="dialog-copy">{description}</p>
      <div className="dialog-actions">
        <button className="button button-outline" onClick={onClose} disabled={pending}>
          取消
        </button>
        <button className="button button-danger" onClick={onConfirm} disabled={pending}>
          {pending ? '处理中...' : confirmLabel}
        </button>
      </div>
    </Modal>
  )
}
