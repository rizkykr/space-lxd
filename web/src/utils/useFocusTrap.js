import { useEffect } from 'react';

const FOCUSABLE = 'button, [href], input, select, textarea, [tabindex]:not([tabindex="-1"])';

// Trap Tab inside `ref`, restore focus to `restoreRef`/previous on close.
export function useFocusTrap(ref, active, restoreRef) {
  useEffect(() => {
    if (!active || !ref.current) return;
    const container = ref.current;
    const previouslyFocused = document.activeElement;
    const restoreTarget = restoreRef?.current || previouslyFocused;

    const focusables = () => Array.from(container.querySelectorAll(FOCUSABLE)).filter(el => !el.disabled && el.offsetParent !== null);
    const first = focusables()[0];
    (first || container).focus?.();

    const onKey = (e) => {
      if (e.key !== 'Tab') return;
      const items = focusables();
      if (items.length === 0) { e.preventDefault(); return; }
      const firstEl = items[0];
      const lastEl = items[items.length - 1];
      if (e.shiftKey && document.activeElement === firstEl) { e.preventDefault(); lastEl.focus(); }
      else if (!e.shiftKey && document.activeElement === lastEl) { e.preventDefault(); firstEl.focus(); }
    };
    container.addEventListener('keydown', onKey);
    return () => { container.removeEventListener('keydown', onKey); restoreTarget?.focus?.(); };
  }, [ref, active, restoreRef]);
}
