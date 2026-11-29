import { useId, useLayoutEffect, useRef } from 'react';
import { useI18n } from '../../i18n';
import { X, Terminal } from 'lucide-react';
import { Card, Button } from '../ui/primitives';
import { EmbeddedTerminal } from '../terminal/EmbeddedTerminal';

export function TerminalModal({ target, onClose, returnFocus }) {
  const targetNodeId = target?.node_id || target?.nodeId;
  const { t } = useI18n();
  const ref = useRef(null);
  const title = useId();
  useLayoutEffect(() => {
    const dialog = ref.current;
    dialog.showModal();
    return () => { if (dialog.open) dialog.close(); };
  }, []);

  return (
    <dialog ref={ref} aria-labelledby={title} className="native-dialog w-[calc(100%-2rem)] max-w-4xl bg-transparent p-0"
      onClose={event => {
        if (event.currentTarget.open) return;
        onClose();
        // The transient menu item is gone, so restore focus to its trigger.
        returnFocus?.current?.focus();
      }}>
      <Card className="max-w-4xl w-full h-[min(600px,calc(100dvh-2rem))] flex flex-col shadow-2xl relative bg-[#090d16] border-border overflow-hidden">
        <div className="bg-background px-4 py-3 border-b border-border flex items-center justify-between">
          <div className="flex items-center gap-2">
            <Terminal className="size-4 text-primary" />
            <span id={title} className="font-mono text-xs text-foreground font-bold">{target?.name}</span>
            <span className="text-[10px] font-mono text-muted-foreground">({target?.node_name || targetNodeId || 'local'})</span>
          </div>
          <Button variant="ghost" size="icon" onClick={() => ref.current.close()} aria-label={t('common.close')}>
            <X className="size-4" />
          </Button>
        </div>
        <div className="min-h-0 flex flex-1">
          <EmbeddedTerminal name={target?.name} nodeId={targetNodeId} />
        </div>
      </Card>
    </dialog>
  );
}
