import { TerminalSession } from './TerminalSession';

export function EmbeddedTerminal({ name, nodeId }) {
  if (!name) return null;
  const query = new URLSearchParams({ name });
  if (nodeId) query.set('nodeId', nodeId);
  return <TerminalSession endpoint={`/ws/terminal?${query}`} background="#090d16" foreground="#10b981" cursor="#38bdf8" />;
}
