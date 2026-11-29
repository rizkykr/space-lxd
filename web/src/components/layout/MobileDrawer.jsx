import { useRef } from 'react';
import { NativeDialog } from '../ui/native-dialog';
import { Sidebar } from './Sidebar';

export function MobileDrawer({ label, onClose }) {
  const gesture = useRef(null);
  const suppressClick = useRef(false);

  function start(event) {
    if (!event.isPrimary || event.button !== 0) return;
    suppressClick.current = false;
    gesture.current = { id: event.pointerId, x: event.clientX, y: event.clientY, dragging: false };
  }

  function move(event) {
    const drag = gesture.current;
    if (drag?.id !== event.pointerId) return;
    const dx = event.clientX - drag.x;
    const dy = event.clientY - drag.y;
    const surface = event.currentTarget;
    if (!drag.dragging) {
      if (Math.abs(dy) >= 10 && Math.abs(dy) >= Math.abs(dx)) {
        gesture.current = null;
        return;
      }
      if (dx > -10 || Math.abs(dx) <= Math.abs(dy)) return;
      drag.dragging = true;
      surface.setPointerCapture(event.pointerId);
    }
    const dialog = surface.closest('dialog');
    dialog.dataset.dragging = '';
    dialog.style.setProperty('--drawer-offset', `${Math.min(0, dx)}px`);
  }

  function finish(event) {
    const drag = gesture.current;
    if (drag?.id !== event.pointerId) return;
    gesture.current = null;
    if (!drag.dragging) return;
    suppressClick.current = true;
    const dialog = event.currentTarget.closest('dialog');
    delete dialog.dataset.dragging;
    if (event.type === 'pointerup' && drag.x - event.clientX >= Math.min(96, dialog.offsetWidth * 0.35)) {
      dialog.close();
    }
    dialog.style.removeProperty('--drawer-offset');
  }

  const close = event => event.currentTarget.closest('dialog').close();

  return (
    <NativeDialog className="console-drawer-panel" aria-label={label} onClose={onClose}>
      <div className="console-drawer-gesture"
        onPointerDown={start} onPointerMove={move} onPointerUp={finish}
        onPointerCancel={finish} onLostPointerCapture={event => {
          if (event.target === event.currentTarget) finish(event);
        }}
        onDragStart={event => event.preventDefault()}
        onClickCapture={event => {
          if (event.detail > 0 && suppressClick.current) {
            event.preventDefault();
            event.stopPropagation();
          }
        }}>
        <Sidebar onNavigate={close} onClose={close} isMobile />
      </div>
    </NativeDialog>
  );
}
