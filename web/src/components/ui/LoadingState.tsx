import { LoaderCircle } from 'lucide-react'

export function LoadingState({ label = '正在加载' }: { label?: string }) {
  return (
    <div className="loading-state" role="status">
      <LoaderCircle size={18} className="spin" />
      <span>{label}</span>
    </div>
  )
}

export function ErrorState({ message, onRetry }: { message: string; onRetry?: () => void }) {
  return (
    <div className="error-state" role="alert">
      <strong>{message}</strong>
      {onRetry && (
        <button className="button button-outline" onClick={onRetry}>
          重新加载
        </button>
      )}
    </div>
  )
}
