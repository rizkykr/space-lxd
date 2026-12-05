import React, { useState, useEffect, useRef } from 'react';
import { Card, Button, Input } from '../ui/primitives';
import { Server, X, Copy, Check, Sparkles } from 'lucide-react';
import { DialogClose, NativeDialog } from '../ui/native-dialog';
import { useI18n } from '../../i18n';

export function AddNodeModal({ joinTokenData, nodes, onClose }) {
  const { t } = useI18n();
  const [nodeNameInput, setNodeNameInput] = useState('');
  const [copied, setCopied] = useState(false);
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

  const markCopied = () => {
    setCopied(true);
    setTimeout(() => setCopied(false), 2000);
  };

  const copyCmd = () => {
    if (!formattedCmd) return;

    if (navigator.clipboard && window.isSecureContext) {
      navigator.clipboard.writeText(formattedCmd).then(() => {
        markCopied();
      }).catch(() => fallbackCopy(formattedCmd));
    } else {
      fallbackCopy(formattedCmd);
    }
  };

  const fallbackCopy = (text) => {
    const previousFocus = document.activeElement;
    const textArea = Object.assign(document.createElement('textarea'), { value: text });
    textArea.setAttribute('readonly', '');
    textArea.style.cssText = 'position:fixed;inset-block-start:0;opacity:0';
    document.body.append(textArea);
    textArea.focus({ preventScroll: true });
    textArea.select();
    try {
      if (document.execCommand('copy')) {
        markCopied();
      }
    } finally {
      textArea.remove();
      previousFocus?.focus({ preventScroll: true });
    }
  };

  return (
    <NativeDialog onClose={onClose} aria-labelledby="add-node-title" className="dialog-panel max-w-xl">
      <Card className="console-dialog max-w-xl w-full p-4 sm:p-6 flex flex-col gap-5 relative">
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
    </NativeDialog>
  );
}

export default AddNodeModal;
