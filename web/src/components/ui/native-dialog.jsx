import { useLayoutEffect, useRef } from 'react';
import { Button } from './primitives';

function requestDialogClose(dialog) {
  if (!dialog?.open || dialog.dataset.busy === 'true' || dialog.hasAttribute('data-closing')) return;
  dialog.setAttribute('data-closing', '');
  const transitions = dialog.getAnimations().filter(animation => ['opacity', 'translate'].includes(animation.transitionProperty));
  void Promise.allSettled(transitions.map(animation => animation.finished)).then(() => {
    if (dialog.isConnected && dialog.open && dialog.hasAttribute('data-closing')) dialog.close();
  });
}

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
    data-busy={busy ? 'true' : undefined}
    closedby={busy ? 'none' : 'closerequest'}
    onCancel={event => {
      event.preventDefault();
      requestDialogClose(event.currentTarget);
    }}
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
      if (lightDismiss && !busy && outsidePress.current && isBackdrop(event)) {
        outsidePress.current = false;
        requestDialogClose(event.currentTarget);
      }
    }}
  >{children}</dialog>;
}

export function DialogClose(props) {
  return <Button {...props} type="button" onClick={event => requestDialogClose(event.currentTarget.closest('dialog'))} />;
}
