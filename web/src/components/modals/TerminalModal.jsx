import { X, Terminal } from 'lucide-react';
import { Card, Button } from '../ui/primitives';
import { EmbeddedTerminal } from '../terminal/EmbeddedTerminal';

export function TerminalModal({ target, onClose }) {
  const targetNodeId = target?.node_id || target?.nodeId;
  return (
    <div className="fixed inset-0 z-50 console-modal-scrim flex items-center justify-center p-4">
      <Card className="max-w-4xl w-full h-[min(600px,calc(100dvh-2rem))] flex flex-col shadow-2xl relative bg-[#090d16] border-border overflow-hidden">
        <div className="bg-background px-4 py-3 border-b border-border flex items-center justify-between">
          <div className="flex items-center gap-2">
            <Terminal className="size-4 text-primary" />
            <span className="font-mono text-xs text-foreground font-bold">{target?.name}</span>
            <span className="text-[10px] font-mono text-muted-foreground">({target?.node_name || targetNodeId || 'local'})</span>
          </div>
          <Button variant="ghost" size="icon" onClick={onClose} aria-label="Close terminal">
            <X className="size-4" />
          </Button>
        </div>
        <div className="min-h-0 flex flex-1">
          <EmbeddedTerminal name={target?.name} nodeId={targetNodeId} />
        </div>
      </Card>
    </div>
  );
}
