import { useLayoutEffect, useRef } from 'react';
import { Button } from './primitives';

export function NativeDialog({ children, className = '', onClose, busy = false, lightDismiss = false, returnFocus, ...props }) {
  const ref = useRef(null);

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
      if (event.currentTarget.open) return;
      onClose?.();
      returnFocus?.current?.focus();
    }}
    onClick={event => {
      const dialog = event.currentTarget;
      if (!lightDismiss || busy || 'closedBy' in dialog || event.target !== dialog) return;
      const { left, right, top, bottom } = dialog.getBoundingClientRect();
      if (event.clientX < left || event.clientX > right || event.clientY < top || event.clientY > bottom) {
        dialog.close();
      }
    }}
  >{children}</dialog>;
}

export function DialogClose(props) {
  return <Button {...props} type="button" onClick={event => event.currentTarget.closest('dialog')?.close()} />;
}
