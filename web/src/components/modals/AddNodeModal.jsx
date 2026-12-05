import React, { useState, useEffect, useRef } from 'react';
import { Card, Button, Input } from '../ui/primitives';
import { Server, X, Copy, Check, Sparkles } from 'lucide-react';
import { DialogClose, NativeDialog } from '../ui/native-dialog';
import { useI18n } from '../../i18n';

export function AddNodeModal({ joinTokenData, nodes, onClose }) {
  const { t } = useI18n();
  const [nodeNameInput, setNodeNameInput] = useState('');
  const [copyStatus, setCopyStatus] = useState('');
  const [detectedNode, setDetectedNode] = useState(null);
  const knownIds = useRef(null);
  // A new database row means registration started; only the online snapshot
  // proves the worker agent has connected.
  useEffect(() => {
    if (knownIds.current === null) {
      knownIds.current = new Set((nodes || []).map(n => n.id));
      return;
    }
    const newly = (nodes || []).find(n => !knownIds.current.has(n.id) && n.status === 'online');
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

  const fallbackCopy = (text, dialog) => {
    if (!dialog) return false;
    const previousFocus = document.activeElement;
    const textArea = Object.assign(document.createElement('textarea'), { value: text });
    textArea.setAttribute('readonly', '');
    textArea.style.cssText = 'position:fixed;inset-block-start:0;opacity:0';
    dialog.append(textArea);
    try {
      textArea.focus({ preventScroll: true });
      textArea.select();
      return document.execCommand('copy');
    } catch {
      return false;
    } finally {
      textArea.remove();
      previousFocus?.focus({ preventScroll: true });
    }
  };

  const copyCmd = (event) => {
    if (!formattedCmd) return;
    setCopyStatus('');
    const report = copied => setCopyStatus(copied ? 'copied' : 'failed');
    const dialog = event.currentTarget.closest('dialog');

    if (window.isSecureContext && navigator.clipboard?.writeText) {
      try {
        navigator.clipboard.writeText(formattedCmd)
          .then(() => report(true))
          .catch(() => report(fallbackCopy(formattedCmd, dialog)));
        return;
      } catch {
        // Fall through to the synchronous copy path while the click is active.
      }
    }
    report(fallbackCopy(formattedCmd, dialog));
  };

  return (
    <NativeDialog onClose={onClose} aria-labelledby="add-node-title" className="dialog-panel max-w-xl">
      <Card className="console-dialog max-w-xl w-full p-4 sm:p-6 flex flex-col gap-4 relative">
        <div className="flex items-center justify-between border-b border-border pb-4">
          <h3 id="add-node-title" className="text-base font-bold text-foreground flex items-center gap-2">
            <Server className="size-5 text-primary" />
            <span>{t('addnode.title')}</span>
          </h3>
          <DialogClose variant="ghost" size="icon" data-dialog-autofocus aria-label={t('common.close')}><X className="size-5" aria-hidden="true" /></DialogClose>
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
            <DialogClose size="sm" className="mt-2 bg-emerald-500 hover:bg-emerald-600 text-white">
              {t('addnode.done')}
            </DialogClose>
          </div>
        ) : (
          <div className="space-y-3">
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

            <div className="space-y-2">
              <label className="text-xs font-mono uppercase text-muted-foreground font-bold">
                {t('addnode.command')}
              </label>
              <div className="overflow-hidden rounded-lg border border-border bg-background">
                <pre className="m-0 whitespace-pre-wrap break-words p-3.5 font-mono text-xs leading-relaxed text-primary select-text">{formattedCmd}</pre>
                <div className="flex flex-wrap items-center justify-between gap-3 border-t border-border px-3 py-2.5">
                  <span className="text-[11px] font-mono text-muted-foreground">
                    ⏳ {t('addnode.tokenExpires', { t: joinTokenData?.expires_in || '30m' })}
                  </span>
                  <Button type="button" onClick={copyCmd} className="min-h-11 flex items-center gap-2">
                    {copyStatus === 'copied' ? <Check className="size-4 text-emerald-400" /> : <Copy className="size-4" />}
                    <span>{t('addnode.copy')}</span>
                  </Button>
                </div>
                <p role="status" aria-live="polite" className={`min-h-0 px-3 text-xs ${copyStatus ? 'pb-2.5' : 'sr-only'} ${copyStatus === 'failed' ? 'text-destructive' : 'text-emerald-400'}`}>
                  {copyStatus === 'copied' ? t('addnode.copied') : copyStatus === 'failed' ? t('addnode.copyFailed') : ''}
                </p>
              </div>
            </div>

            <div className="text-[11px] leading-relaxed text-muted-foreground bg-accent/30 p-3 rounded border border-border font-sans">
              💡 {t('addnode.sshNote')}
            </div>
          </div>
        )}
      </Card>
    </NativeDialog>
  );
}

export default AddNodeModal;
