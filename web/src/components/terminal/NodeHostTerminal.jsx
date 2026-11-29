import { TerminalSession } from './TerminalSession';

export function NodeHostTerminal({ nodeId }) {
  if (!nodeId) return null;
  return <TerminalSession endpoint={`/ws/node-terminal?nodeId=${encodeURIComponent(nodeId)}`} background="#0a0f1a" foreground="#e2e8f0" cursor="#f59e0b" />;
}
