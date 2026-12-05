import { useQuery, useQueryClient } from '@tanstack/react-query';
import { sshKeysQuery } from '../utils/queries';
import React, { useState } from 'react';
import { useOutletContext } from '../utils/outletContext';
import { Card, Button, Badge, Input, Textarea } from '../components/ui/primitives';
import { DialogClose, NativeDialog } from '../components/ui/native-dialog';
import { ConfirmDialog } from '../components/modals/ConfirmDialog';
import { DataError, SkeletonRows } from '../components/ui/loading';
import { useI18n } from '../i18n';
import { Plus, Pencil, Trash2 } from 'lucide-react';

const emptyKey = { name: '', public_key: '' };

export function SSHKeysPage() {
  const { t } = useI18n();
  const queryClient = useQueryClient();
  const keys = useQuery(sshKeysQuery);
  const sshKeys = Array.isArray(keys.data) ? keys.data : [];
  const [keyDialogOpen, setKeyDialogOpen] = useState(false);
  const [editingKey, setEditingKey] = useState(null);
  const [keyForm, setKeyForm] = useState(emptyKey);
  const [deletingKey, setDeletingKey] = useState(null);
  const [loading, setLoading] = useState(false);
  const { addToast } = useOutletContext();

  const openKeyDialog = (key = null) => {
    setKeyDialogOpen(true);
    setEditingKey(key);
    setKeyForm(key ? { name: key.name, public_key: key.public_key } : emptyKey);
  };

  const handleSaveKey = async (e) => {
    e.preventDefault();
    setLoading(true);
    try {
      const response = await fetch(editingKey ? `/api/ssh-keys?id=${encodeURIComponent(editingKey.id)}` : '/api/ssh-keys', {
        method: editingKey ? 'PUT' : 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(keyForm),
      });
      if (!response.ok) throw new Error(await response.text());
      addToast('success', t(editingKey ? 'keys.updated' : 'keys.added', { name: keyForm.name }));
      setKeyDialogOpen(false);
      void queryClient.invalidateQueries({ queryKey: sshKeysQuery.queryKey });
    } catch (error) {
      addToast('error', error.message);
    } finally {
      setLoading(false);
    }
  };

  const handleDeleteKey = async () => {
    setLoading(true);
    try {
      const response = await fetch(`/api/ssh-keys?id=${encodeURIComponent(deletingKey.id)}`, { method: 'DELETE' });
      if (!response.ok) throw new Error(await response.text());
      addToast('success', t('keys.deleted', { name: deletingKey.name }));
      setDeletingKey(null);
      void queryClient.invalidateQueries({ queryKey: sshKeysQuery.queryKey });
    } catch (error) {
      addToast('error', error.message);
    } finally {
      setLoading(false);
    }
  };

  return (
    <div className="console-page">
      <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-4">
        <div>
          <h1 className="console-page-title">{t('keys.title')}</h1>
          <p className="console-page-description">{t('keys.subtitle')}</p>
        </div>
        <Button type="button" onClick={() => openKeyDialog()} className="w-full sm:w-auto">
          <Plus className="size-4 mr-1.5" aria-hidden="true" />{t('keys.addKey')}
        </Button>
      </div>

      <Card className="workspace-panel ssh-keys-panel">
        <h2 className="text-xs font-bold text-muted-foreground uppercase tracking-wider font-mono">
          {t('keys.registered', { n: sshKeys.length })}
        </h2>
        {keys.isPending ? <SkeletonRows /> : !keys.data && keys.isError ? <DataError retry={keys.refetch} /> : sshKeys.length === 0 ? (
          <p className="text-xs font-mono text-muted-foreground italic">{t('keys.noKeys')}</p>
        ) : (
          <div className="ssh-key-table-wrap" role="region" aria-label={t('keys.title')} tabIndex="0">
            <table className="ssh-key-table">
              <caption className="sr-only">{t('keys.title')}</caption>
              <thead><tr>
                <th scope="col">{t('keys.labelName')}</th>
                <th scope="col">{t('keys.publicKey')}</th>
                <th scope="col">{t('keys.status')}</th>
                <th scope="col"><span className="sr-only">{t('keys.actions')}</span></th>
              </tr></thead>
              <tbody>{sshKeys.map(key => (
                <tr key={key.id}>
                  <th scope="row">{key.name}</th>
                  <td><code>{key.public_key}</code></td>
                  <td><Badge variant="outline">{t('keys.registeredBadge')}</Badge></td>
                  <td><div className="ssh-key-actions">
                    <Button type="button" variant="ghost" size="icon" aria-label={t('keys.edit', { name: key.name })} onClick={() => openKeyDialog(key)}>
                      <Pencil className="size-4" aria-hidden="true" />
                    </Button>
                    <Button type="button" variant="ghost" size="icon" aria-label={t('keys.remove', { name: key.name })} onClick={() => setDeletingKey(key)}>
                      <Trash2 className="size-4 text-destructive" aria-hidden="true" />
                    </Button>
                  </div></td>
                </tr>
              ))}</tbody>
            </table>
          </div>
        )}
      </Card>

      {keyDialogOpen && (
        <NativeDialog onClose={() => setKeyDialogOpen(false)} busy={loading} lightDismiss={!loading} aria-labelledby="ssh-key-dialog-title" className="dialog-panel max-w-xl">
          <Card className="p-4 sm:p-6 border-border bg-card font-sans">
            <form onSubmit={handleSaveKey} className="space-y-4">
              <div>
                <h1 id="ssh-key-dialog-title" className="text-lg font-bold">{t(editingKey ? 'keys.editTitle' : 'keys.addTitle')}</h1>
                <p className="text-sm text-muted-foreground">{t('keys.dialogDescription')}</p>
              </div>
              <div className="space-y-2">
                <label htmlFor="ssh-key-name">{t('keys.labelName')}</label>
                <Input id="ssh-key-name" type="text" placeholder="dev-laptop-key" value={keyForm.name}
                  onChange={e => setKeyForm({ ...keyForm, name: e.target.value })} required data-dialog-autofocus />
              </div>
              <div className="space-y-2">
                <label htmlFor="ssh-key-value">{t('keys.publicKey')}</label>
                <Textarea id="ssh-key-value" rows="4" placeholder={t('keys.keyPlaceholder')} value={keyForm.public_key}
                  onChange={e => setKeyForm({ ...keyForm, public_key: e.target.value })} required />
              </div>
              <div className="flex justify-end gap-2 border-t border-border pt-3">
                <DialogClose variant="outline" disabled={loading}>{t('confirm.cancel')}</DialogClose>
                <Button type="submit" disabled={loading}>{t(editingKey ? 'keys.saveEdit' : 'keys.addKey')}</Button>
              </div>
            </form>
          </Card>
        </NativeDialog>
      )}

      <ConfirmDialog isOpen={Boolean(deletingKey)} title={t('keys.deleteTitle')}
        message={t('keys.deleteMessage', { name: deletingKey?.name })} confirmLabel={t('keys.deleteConfirm')}
        loading={loading} onConfirm={handleDeleteKey} onClose={() => setDeletingKey(null)} />
    </div>
  );
}

export default SSHKeysPage;
