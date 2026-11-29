import { useLayoutEffect, useRef } from 'react';
import { Button } from './primitives';

export function NativeDialog({ children, className = '', onClose, busy = false, lightDismiss = true, returnFocus, ...props }) {
  const ref = useRef(null);
  const outsidePress = useRef(false);

  function isBackdrop(event) {
    const dialog = event.currentTarget;
    if (event.target !== dialog) return false;
    const { left, right, top, bottom } = dialog.getBoundingClientRect();
    return event.clientX < left || event.clientX > right || event.clientY < top || event.clientY > bottom;
  }

  useLayoutEffect(() => {
    const dialog = ref.current;
    dialog.querySelector('[data-dialog-autofocus]')?.setAttribute('autofocus', '');
    dialog.showModal();
    return () => {
      if (dialog.open) dialog.close();
    };
  }, []);

  return <dialog
    {...props}
    ref={ref}
    className={`native-dialog ${className}`}
    closedby={busy ? 'none' : lightDismiss ? 'any' : 'closerequest'}
    onCancel={event => { if (busy) event.preventDefault(); }}
    onClose={event => {
      const dialog = event.currentTarget;
      if (dialog.open) return;
      returnFocus?.current?.focus();
      const transitions = dialog.getAnimations?.().filter(animation => animation.transitionProperty === 'translate');
      if (transitions?.length) {
        void Promise.allSettled(transitions.map(animation => animation.finished)).then(() => {
          if (dialog.isConnected && !dialog.open) onClose?.();
        });
      } else {
        onClose?.();
      }
    }}
    onPointerDownCapture={event => { outsidePress.current = event.isPrimary && isBackdrop(event); }}
    onClick={event => {
      if (lightDismiss && !busy && !('closedBy' in event.currentTarget) && outsidePress.current && isBackdrop(event)) {
        event.currentTarget.close();
      }
    }}
  >{children}</dialog>;
}

export function DialogClose(props) {
  return <Button {...props} type="button" onClick={event => event.currentTarget.closest('dialog')?.close()} />;
}
