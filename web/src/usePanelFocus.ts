import { useEffect } from 'react'
import type { RefObject } from 'react'

// A deep link can arrive before both the JS chunk and the target's data. Watch only
// the current workspace and cancel the previous request when navigation changes.
export function usePanelFocus(container: RefObject<HTMLElement | null>, selector?: string, request?: object) {
  useEffect(() => {
    const root = container.current
    if (!root || !selector) return

    function reveal(target: HTMLElement) {
      if (target.closest('[hidden]')) return
      const details = target instanceof HTMLDetailsElement
      if (details) target.open = true
      const focus = details ? target.querySelector('summary')
        : target.matches('[tabindex],a,button,input,select,textarea') ? target
          : target.querySelector<HTMLElement>('h2,h3,h4,h5,summary,button,a,input')
      if (focus && !focus.hasAttribute('tabindex') && focus.tabIndex < 0) focus.tabIndex = -1
      target.scrollIntoView({ behavior: window.matchMedia('(prefers-reduced-motion: reduce)').matches ? 'instant' : 'smooth', block: 'start' })
      focus?.focus({ preventScroll: true })
    }

    const target = root.querySelector<HTMLElement>(selector)
    if (target) {
      reveal(target)
      return
    }
    const observer = new MutationObserver(() => {
      const target = root.querySelector<HTMLElement>(selector)
      if (!target) return
      observer.disconnect()
      reveal(target)
    })
    observer.observe(root, { childList: true, subtree: true })
    return () => observer.disconnect()
  }, [container, selector, request])
}
