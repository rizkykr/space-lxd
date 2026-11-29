import { useQuery, useQueryClient } from '@tanstack/react-query';
import { sshKeysQuery } from '../utils/queries';
import { DataError, SkeletonRows } from '../components/ui/loading';
import React, { useState } from 'react';
import { useOutletContext } from '../utils/outletContext';
import { SectionNavigation } from '../components/ui/workspace';
import { Card, Button, Badge, Input, Textarea } from '../components/ui/primitives';
import { Key, Sparkles } from 'lucide-react';
import { useI18n } from '../i18n';

export function SSHKeysAndTemplatesPage() {
  const { t } = useI18n();
  const [section, setSection] = useState('keys');
  const queryClient = useQueryClient();
  const keys = useQuery({ ...sshKeysQuery, enabled: section === 'keys' });
  const sshKeys = Array.isArray(keys.data) ? keys.data : [];
  const [keyForm, setKeyForm] = useState({ name: '', public_key: '' });
  const [loading, setLoading] = useState(false);
  const { addToast } = useOutletContext();

  const handleAddKey = async (e) => {
    e.preventDefault();
    setLoading(true);
    try {
      const res = await fetch('/api/ssh-keys', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(keyForm)
      });
      if (res.ok) {
        addToast('success', t('keys.added', { name: keyForm.name }));
        setKeyForm({ name: '', public_key: '' });
        void queryClient.invalidateQueries({ queryKey: sshKeysQuery.queryKey });
      } else {
        addToast('error', await res.text());
      }
    } catch (e) {
      addToast('error', e.message);
    } finally {
      setLoading(false);
    }
  };

  const handleDeleteKey = async (id) => {
    try {
      const response = await fetch(`/api/ssh-keys?id=${encodeURIComponent(id)}`, { method: 'DELETE' });
      if (!response.ok) throw new Error(await response.text());
      void queryClient.invalidateQueries({ queryKey: sshKeysQuery.queryKey });
    } catch (error) {
      addToast('error', error.message);
    }
  };

  // Real backend cloud-init presets (template_preset); nothing else is pre-installed.
  const templates = [
    { id: 'none', title: 'Clean base', desc: 'Unprivileged base image, timezone + optional SSH key.', tag: 'LXD' },
    { id: 'docker', title: 'Docker host', desc: 'cloud-init runcmd: curl -fsSL https://get.docker.com | sh', tag: 'cloud-init' },
    { id: 'nginx', title: 'Nginx', desc: 'cloud-init runcmd: apt-get install -y nginx', tag: 'cloud-init' },
    { id: 'nodejs', title: 'Node.js 22 + PM2', desc: 'cloud-init runcmd: NodeSource 22 + npm i -g pm2', tag: 'cloud-init' },
    { id: 'python', title: 'Python', desc: 'cloud-init runcmd: python3 + pip + venv', tag: 'cloud-init' }
  ];

  return (
    <div className="console-page">
      <div>
        <h1 className="console-page-title">
          {t('keys.title')}
        </h1>
        <p className="console-page-description">{t('keys.subtitle')}</p>
      </div>

      <SectionNavigation label={t('keys.title')} value={section} onChange={setSection} sections={[
        ['keys', t('keys.manage'), Key],
        ['templates', t('keys.templates'), Sparkles],
      ]} />
      <div hidden={section !== 'keys'}>
        <div className="workspace-layout workspace-key-layout">
          <section className="workspace-content">
            <Card className="workspace-panel">
              {keys.isPending ? <SkeletonRows /> : !keys.data && keys.isError ? <DataError retry={keys.refetch} /> : <div className="space-y-2 pt-2">
                <h3 className="text-xs font-bold text-muted-foreground uppercase tracking-wider font-mono">
                  {t('keys.registered', { n: sshKeys.length })}
                </h3>
                {sshKeys.length === 0 ? (
                  <p className="text-xs font-mono text-muted-foreground italic">{t('keys.noKeys')}</p>
                ) : (
                  sshKeys.map(k => (
                    <div key={k.id} className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1 rounded-md border border-border bg-background p-3 font-mono text-xs">
                      <div>
                        <p className="text-foreground font-bold break-all">{k.name}</p>
                        <p className="text-[10px] text-muted-foreground break-all">{k.public_key}</p>
                      </div>
                      <div className="flex items-center gap-2">
                        <Badge variant="outline">{t('keys.registeredBadge')}</Badge>
                        <button title="Remove key" className="entity-edit text-destructive hover:underline" aria-label={t('console.removeKey', { name: k.name })}
                          onClick={() => handleDeleteKey(k.id)}>✕</button>
                      </div>
                    </div>
                  ))
                )}
              </div>}
            </Card>
          </section>
          <aside className="workspace-aside">
            <Card className="workspace-panel">
              <h2 className="text-sm font-bold text-foreground flex items-center gap-2">
                <Key className="size-4 text-amber-400" />
                <span>{t('keys.manage')}</span>
              </h2>

              <form onSubmit={handleAddKey} className="space-y-3 text-xs font-mono">
                <div>
                  <label htmlFor="ssh-key-name">{t('keys.labelName')}</label>
                  <Input
                    id="ssh-key-name"
                    type="text"
                    placeholder="dev-laptop-key"
                    value={keyForm.name}
                    onChange={e => setKeyForm({ ...keyForm, name: e.target.value })}
                    required
                  />
                </div>
                <div>
                  <label htmlFor="ssh-key-value">{t('keys.publicKey')}</label>
                  <Textarea
                    id="ssh-key-value"
                    rows="3"
                    placeholder="ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAI..."
                    value={keyForm.public_key}
                    onChange={e => setKeyForm({ ...keyForm, public_key: e.target.value })}
                    required
                  />
                </div>
                <Button type="submit" disabled={loading}>
                  {t('keys.addKey')}
                </Button>
              </form>

            </Card>
          </aside>
        </div>
      </div>

      <div hidden={section !== 'templates'}>
        <Card className="workspace-panel">
          <h2 className="text-sm font-bold text-foreground flex items-center gap-2">
            <Sparkles className="size-4 text-primary" />
            <span>{t('keys.templates')}</span>
          </h2>

          <div className="workspace-template-grid">
            {templates.map((tpl, i) => (
              <div key={i} className="p-4 bg-background border border-border rounded-md space-y-2">
                <div className="flex items-center justify-between">
                  <h3 className="font-bold text-foreground text-xs">{tpl.title}</h3>
                  <Badge variant="info">{tpl.tag}</Badge>
                </div>
                <p className="text-xs text-muted-foreground font-sans">{tpl.desc}</p>
              </div>
            ))}
          </div>
        </Card>
      </div>
    </div>
  );
}

export default SSHKeysAndTemplatesPage;
