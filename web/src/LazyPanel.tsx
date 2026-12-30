import { Component, lazy, Suspense, useEffect, useState } from 'react'
import type { ComponentType, ReactNode } from 'react'
import { t, useLocale } from './i18n'
import type { I18nKey } from './i18n'
import { LoadingState, RequestError } from './ProjectUI'

function PanelStatus({ label, onRetry }: { label: I18nKey; onRetry?: () => void }) {
  const locale = useLocale()
  const name = t(locale, label)
  if (onRetry) {
    const message = locale === 'en' ? `Could not load ${name}.` : `无法加载“${name}”。`
    return <RequestError message={message} onRetry={onRetry} />
  }
  return <LoadingState message={locale === 'en' ? `Loading ${name}…` : `正在加载“${name}”…`} />
}

// Declare each panel once at module scope. A failed import or render only replaces that panel.
export function lazyPanel<Props extends object>(label: I18nKey, load: () => Promise<ComponentType<Props>>) {
  const createPanel = () => lazy(async () => ({ default: await load() }))
  let current = createPanel()
  return class LazyPanel extends Component<Props, { failed: boolean; Panel: typeof current }> {
    state = { failed: false, Panel: current }

    static getDerivedStateFromError() {
      return { failed: true }
    }

    componentDidCatch() {
      // React.lazy caches the rejection. Retry and future mounts must not reuse it.
      // Existing instances keep their own Panel so their drafts are unaffected.
      if (this.state.Panel === current) current = createPanel()
    }

    retry = () => this.setState({ failed: false, Panel: current })

    render() {
      const { failed, Panel } = this.state
      if (failed) return <PanelStatus label={label} onRetry={this.retry} />
      return (
        <Suspense fallback={<PanelStatus label={label} />}>
          <Panel {...this.props} />
        </Suspense>
      )
    }
  }
}

export function MountOnVisit({ active, children }: { active: boolean; children: ReactNode }) {
  const [visited, setVisited] = useState(active)
  useEffect(() => {
    if (active) setVisited(true)
  }, [active])
  return active || visited ? children : null
}
