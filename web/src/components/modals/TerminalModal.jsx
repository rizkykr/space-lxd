import { useId } from 'react';
import { useI18n } from '../../i18n';
import { X, Terminal } from 'lucide-react';
import { Card } from '../ui/primitives';
import { DialogClose, NativeDialog } from '../ui/native-dialog';
import { EmbeddedTerminal } from '../terminal/EmbeddedTerminal';

export function TerminalModal({ target, onClose, returnFocus }) {
  const targetNodeId = target?.node_id || target?.nodeId;
  const { t } = useI18n();
  const title = useId();
  return (
    <NativeDialog aria-labelledby={title} className="dialog-panel max-w-4xl" onClose={onClose} returnFocus={returnFocus}>
      <Card className="max-w-4xl w-full h-[min(600px,calc(100dvh-2rem))] flex flex-col shadow-2xl relative bg-[#090d16] border-border overflow-hidden">
        <div className="bg-background px-4 py-3 border-b border-border flex items-center justify-between">
          <div className="flex items-center gap-2">
            <Terminal className="size-4 text-primary" />
            <span id={title} className="font-mono text-xs text-foreground font-bold">{target?.name}</span>
            <span className="text-[10px] font-mono text-muted-foreground">({target?.node_name || targetNodeId || 'local'})</span>
          </div>
          <DialogClose variant="ghost" size="icon" aria-label={t('common.close')}>
            <X className="size-4" />
          </DialogClose>
        </div>
        <div className="min-h-0 flex flex-1">
          <EmbeddedTerminal name={target?.name} nodeId={targetNodeId} />
        </div>
      </Card>
    </NativeDialog>
  );
}
