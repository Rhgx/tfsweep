// The app window has no native title bar; the host binds these functions. In a browser they are missing.
export type WindowAction =
  | 'state'
  | 'drag'
  | 'minimize'
  | 'maximize'
  | 'close'
  | 'resize-top'
  | 'resize-top-left'
  | 'resize-top-right';

declare global {
  interface Window {
    tfSweepFrame?: (background: string) => Promise<void>;
    // Resolves to whether the window is maximized after the action.
    tfSweepWindow?: (action: WindowAction) => Promise<boolean>;
  }
}

// The host adds its functions before the page's scripts run.
export const inAppWindow = typeof window.tfSweepWindow === 'function';

export function windowAction(action: WindowAction): Promise<boolean> {
  return window.tfSweepWindow?.(action) ?? Promise.resolve(false);
}

export function matchFrame(top: HTMLElement): () => void {
  const set = window.tfSweepFrame;
  if (!set) return () => {};
  const send = () => {
    set(getComputedStyle(top).backgroundColor).catch(() => {});
  };
  send();
  const scheme = matchMedia('(prefers-color-scheme: dark)');
  scheme.addEventListener('change', send);
  return () => scheme.removeEventListener('change', send);
}
