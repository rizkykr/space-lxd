import React, { useState, useEffect, useRef } from 'react';
import { Card, Button, Input } from '../ui/primitives';
import { Server, X, Copy, Check, Sparkles } from 'lucide-react';
import { useFocusTrap } from '../../utils/useFocusTrap';
import { useI18n } from '../../i18n';

export function AddNodeModal({ joinTokenData, nodes, onClose }) {
  const { t } = useI18n();
  const [nodeNameInput, setNodeNameInput] = useState('');
  const [copied, setCopied] = useState(false);
  const [detectedNode, setDetectedNode] = useState(null);
  const knownIds = useRef(null);
  const dialogRef = useRef(null);
  useFocusTrap(dialogRef, true);
  useEffect(() => {
    const close = (event) => { if (event.key === 'Escape') onClose(); };
    document.addEventListener('keydown', close);
    return () => document.removeEventListener('keydown', close);
  }, [onClose]);

  // Realtime detection via the dashboard WebSocket snapshot (no polling):
  // when a new node appears in `nodes`, flag it as joined.
  useEffect(() => {
    if (knownIds.current === null) {
      knownIds.current = new Set((nodes || []).map(n => n.id));
      return;
    }
    const newly = (nodes || []).find(n => !knownIds.current.has(n.id));
    if (newly) {
      knownIds.current.add(newly.id);
      setDetectedNode(newly);
    }
  }, [nodes]);

  const rawCmd = joinTokenData?.join_command || '';
  
  // Format join command with --name flag if user provides custom name
  // sanitize to avoid breaking/injecting the shell snippet
  const safeName = nodeNameInput.trim().replace(/["'`\\$;|&<>\n\r]/g, '').replace(/\s+/g, ' ').trim();
  const formattedCmd = safeName
    ? `${rawCmd} --name "${safeName}"`
    : rawCmd;

  const copyCmd = () => {
    if (!formattedCmd) return;
    
    if (navigator.clipboard && window.isSecureContext) {
      navigator.clipboard.writeText(formattedCmd).then(() => {
        setCopied(true);
        setTimeout(() => setCopied(false), 2000);
      }).catch(() => fallbackCopy(formattedCmd));
    } else {
      fallbackCopy(formattedCmd);
    }
  };

  const fallbackCopy = (text) => {
    const textArea = document.createElement("textarea");
    textArea.value = text;
    textArea.style.position = "fixed";
    textArea.style.left = "-999999px";
    document.body.appendChild(textArea);
    textArea.focus();
    textArea.select();
    try {
      document.execCommand('copy');
      setCopied(true);
      setTimeout(() => setCopied(false), 2000);
    } catch (err) {}
    document.body.removeChild(textArea);
  };

  return (
    <div ref={dialogRef} className="fixed inset-0 z-50 console-modal-scrim flex items-center justify-center p-4" role="dialog" aria-modal="true" aria-labelledby="add-node-title">
      <Card className="console-dialog max-w-xl w-full p-4 sm:p-6 flex flex-col gap-5 relative">
        <div className="flex items-center justify-between border-b border-border pb-4">
          <h3 id="add-node-title" className="text-base font-bold text-foreground flex items-center gap-2">
            <Server className="size-5 text-primary" />
            <span>{t('addnode.title')}</span>
          </h3>
          <Button variant="ghost" size="icon" onClick={onClose} aria-label="Close"><X className="size-5" aria-hidden="true" /></Button>
        </div>

        {detectedNode ? (
          <div className="bg-emerald-500/10 border border-emerald-500/30 p-4 rounded-lg space-y-2 text-emerald-400">
            <div className="flex items-center gap-2 font-bold text-sm">
              <Sparkles className="size-4 animate-bounce" />
              <span>{t('addnode.detectedTitle')}</span>
            </div>
            <p className="text-xs font-mono text-foreground">
              {t('addnode.detectedMsg', { name: detectedNode.name, ip: detectedNode.ip })}
            </p>
            <Button size="sm" className="mt-2 bg-emerald-500 hover:bg-emerald-600 text-white" onClick={onClose}>
              {t('addnode.done')}
            </Button>
          </div>
        ) : (
          <div className="space-y-4">
            <div className="space-y-1.5">
              <label htmlFor="worker-name" className="text-xs font-mono uppercase text-muted-foreground font-bold">
                {t('addnode.nodeName')}
              </label>
              <Input
                id="worker-name"
                type="text"
                value={nodeNameInput}
                onChange={(e) => setNodeNameInput(e.target.value)}
                placeholder={t('addnode.nodeNamePlaceholder')}
                className="text-xs font-mono"
              />
              <p className="text-[11px] text-muted-foreground">
                {t('addnode.nodeNameHint', { name: nodeNameInput.trim() || 'Worker-01' })}
              </p>
            </div>

            <div className="space-y-1.5">
              <label className="text-xs font-mono uppercase text-muted-foreground font-bold">
                {t('addnode.command')}
              </label>
              <div className="bg-background border border-border rounded-md p-3.5 font-mono text-xs text-primary break-all select-all relative group">
                {formattedCmd}
              </div>
            </div>

            <div className="flex items-center justify-between pt-2">
              <span className="text-xs font-mono text-muted-foreground">
                ⏳ {t('addnode.tokenExpires', { t: joinTokenData?.expires_in || '30m' })}
              </span>
              <Button onClick={copyCmd} className="flex items-center gap-2">
                {copied ? (
                  <>
                    <Check className="size-4 text-emerald-400" />
                    <span>{t('addnode.copied')}</span>
                  </>
                ) : (
                  <>
                    <Copy className="size-4" />
                    <span>{t('addnode.copy')}</span>
                  </>
                )}
              </Button>
            </div>

            <div className="text-[11px] text-muted-foreground bg-accent/30 p-3 rounded border border-border font-mono">
              💡 {t('addnode.sshNote')}
            </div>
          </div>
        )}
      </Card>
    </div>
  );
}

export default AddNodeModal;
