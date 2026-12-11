import { Eraser, ListChecks, Package, TriangleAlert } from 'lucide-react';
import type { LucideIcon } from 'lucide-react';
import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import type { MouseEvent } from 'react';
import { count } from '../format';
import { inAppWindow, matchFrame, windowAction } from '../titlebar';
import { WindowControls } from './WindowControls';

export type Page = 'remove' | 'exceptions' | 'mods';

const PAGES: readonly { page: Page; label: string; Icon: LucideIcon }[] = [
  { page: 'remove', label: 'Remove', Icon: Eraser },
  { page: 'exceptions', label: 'Exceptions', Icon: ListChecks },
  { page: 'mods', label: 'Mods', Icon: Package },
];

export function pageFromHash(hash: string): Page {
  const name = hash.replace(/^#/, '');
  return PAGES.find((p) => p.page === name)?.page ?? 'remove';
}

export function pageLabel(page: Page): string {
  return PAGES.find((p) => p.page === page)?.label ?? '';
}

interface NavProps {
  page: Page;
  exceptions: number; // items and effects with an exception
  others: number; // other mods replacing some of the same files
}

function dragWindow(e: MouseEvent) {
  if (e.button !== 0 || (e.target instanceof Element && e.target.closest('a, button'))) return;
  e.preventDefault();
  windowAction('drag').catch(() => {});
}

export function Nav({ page, exceptions, others }: NavProps) {
  const top = useRef<HTMLElement>(null);
  const nav = useRef<HTMLElement>(null);
  const [bar, setBar] = useState<{ left: number; width: number; animate: boolean } | null>(null);
  const mounted = useRef(false);

  useEffect(() => (top.current ? matchFrame(top.current) : undefined), []);

  useLayoutEffect(() => {
    const el = nav.current;
    if (!el) return;
    const measure = (animate: boolean) => {
      const active = el.querySelector<HTMLElement>('a[aria-current="page"]');
      if (!active) return;
      setBar((prev) =>
        prev && prev.left === active.offsetLeft && prev.width === active.offsetWidth
          ? prev
          : { left: active.offsetLeft, width: active.offsetWidth, animate },
      );
    };
    measure(mounted.current);
    mounted.current = true;
    const ro = new ResizeObserver(() => measure(false));
    ro.observe(el);
    return () => ro.disconnect();
  }, [page, exceptions, others]);

  const brand = <h1 className="brand">TF Sweep</h1>;
  return (
    <header className={inAppWindow ? 'top framed' : 'top'} ref={top} onMouseDown={inAppWindow ? dragWindow : undefined}>
      {inAppWindow && brand}
      <div className="top-inner">
        {!inAppWindow && brand}
        <nav aria-label="Pages" ref={nav} className={bar ? 'has-indicator' : undefined}>
          {PAGES.map(({ page: p, label, Icon }) => (
            <a key={p} href={`#${p}`} aria-current={p === page ? 'page' : undefined}>
              <Icon className="icon" aria-hidden="true" />
              <span className="nav-label" data-text={label}>{label}</span>
              {p === 'exceptions' && exceptions > 0 && <span className="tally">{count(exceptions)}</span>}
              {p === 'mods' && others > 0 && (
                // A mark, not only a color, so the warning does not rely on color alone.
                <span className="tally warn">
                  <TriangleAlert className="icon" aria-hidden="true" />
                  {count(others)}
                  <span className="sr-only"> with the same files</span>
                </span>
              )}
            </a>
          ))}
          {bar && (
            <span
              className={bar.animate ? 'nav-indicator animate' : 'nav-indicator'}
              aria-hidden="true"
              style={{ width: bar.width, transform: `translateX(${bar.left}px)` }}
            />
          )}
        </nav>
      </div>
      {inAppWindow && <WindowControls />}
    </header>
  );
}
