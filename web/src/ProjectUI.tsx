import { formatLocaleDate, t, useLocale } from './i18n'

export function ProjectDate({ value, withTime = false }: { value: string; withTime?: boolean }) {
  const locale = useLocale()
  return <time dateTime={value}>{formatLocaleDate(locale, value, withTime ? 'short' : false)}</time>
}

export function LoadingState({ message }: { message: string }) {
  return (
    <div className="loading-state" role="status">
      <p>{message}</p>
      <div className="loading-lines" aria-hidden="true"><span /><span /></div>
    </div>
  )
}

export function RequestError({ message, onRetry }: { message: string; onRetry: () => void }) {
  const locale = useLocale()
  return (
    <div className="request-error">
      <p role="alert">{message}</p>
      <button className="button outline" type="button" onClick={onRetry}>{t(locale, 'details.retry')}</button>
    </div>
  )
}
