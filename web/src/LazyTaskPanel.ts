import { lazyPanel } from './LazyPanel'

// Keep the compute editor out of the docked conversation until a task is expanded.
export const TaskPanel = lazyPanel('tab.compute', async () => (await import('./TaskPanel')).TaskPanel)
