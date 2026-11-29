import React, { useState } from 'react';
import { Card, Button, Field, FieldLabel, Input } from '../components/ui/primitives';
import { Key, AlertCircle, CheckCircle2 } from 'lucide-react';
import { useI18n } from '../i18n';
import { useAuth } from '../utils/authContext';

export function ProfilePage() {
  const { t } = useI18n();
  const { user } = useAuth();
  const [passForm, setPassForm] = useState({ old_password: '', new_password: '', confirm_password: '' });
  const [statusMsg, setStatusMsg] = useState({ type: '', text: '' });

  const [submitting, setSubmitting] = useState(false);

  const handleChangePassword = async (e) => {
    e.preventDefault();
    if (submitting) return;
    setStatusMsg({ type: '', text: '' });

    if (passForm.new_password !== passForm.confirm_password) {
      return setStatusMsg({ type: 'error', text: t('profile.passwordMismatch') });
    }

    setSubmitting(true);
    try {
      const response = await fetch('/api/auth/change-password', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          username: user.username,
          old_password: passForm.old_password,
          new_password: passForm.new_password,
        }),
      });
      if (!response.ok) throw new Error(await response.text());
      setStatusMsg({ type: 'success', text: t('profile.passwordUpdated') });
      setPassForm({ old_password: '', new_password: '', confirm_password: '' });
    } catch (e) {
      setStatusMsg({ type: 'error', text: e.message });
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div className="console-page">
      <div>
        <h1 className="console-page-title">
          {t('profile.title')}
        </h1>
        <p className="console-page-description">{t('profile.subtitle')}</p>
      </div>

      <div className="workspace-layout refine-profile">
        <section className="workspace-content">
          <Card className="workspace-panel">
            <form onSubmit={handleChangePassword} className="flex max-w-xl flex-col gap-4">
              <h3 className="text-sm font-bold text-foreground flex items-center gap-2">
                <Key className="size-4 text-primary" />
                <span>{t('profile.changePassword')}</span>
              </h3>

              {statusMsg.text && (
                <div className={`p-3 rounded-md flex items-center gap-2 font-mono ${statusMsg.type === 'success' ? 'bg-emerald-500/10 text-emerald-700 dark:text-emerald-300 border border-emerald-500/30' : 'bg-destructive/10 text-destructive border border-destructive/30'}`}>
                  {statusMsg.type === 'success' ? <CheckCircle2 className="size-4 shrink-0" /> : <AlertCircle className="size-4 shrink-0" />}
                  <span>{statusMsg.text}</span>
                </div>
              )}

              <Field>
                <FieldLabel htmlFor="old_password">{t('profile.currentPassword')}</FieldLabel>
                <Input
                  id="old_password"
                  autoComplete="current-password"
                  type="password"
                  value={passForm.old_password}
                  onChange={(e) => setPassForm({ ...passForm, old_password: e.target.value })}
                  required
                />
              </Field>

              <Field>
                <FieldLabel htmlFor="new_password">{t('profile.newPassword')}</FieldLabel>
                <Input
                  id="new_password"
                  autoComplete="new-password"
                  type="password"
                  value={passForm.new_password}
                  onChange={(e) => setPassForm({ ...passForm, new_password: e.target.value })}
                  required
                />
              </Field>

              <Field>
                <FieldLabel htmlFor="confirm_password">{t('profile.confirmPassword')}</FieldLabel>
                <Input
                  id="confirm_password"
                  autoComplete="new-password"
                  type="password"
                  value={passForm.confirm_password}
                  onChange={(e) => setPassForm({ ...passForm, confirm_password: e.target.value })}
                  required
                />
              </Field>

              <Button type="submit" disabled={submitting} aria-busy={submitting}>
                {t('profile.updatePassword')}
              </Button>
            </form>
          </Card>
        </section>
        <aside className="workspace-aside">
          <Card className="workspace-panel refine-profile-account">
            <div className="workspace-account">
              <span className="console-avatar" aria-hidden="true">{(user?.username || 'A')[0].toUpperCase()}</span>
              <div><h2>{user?.username || 'admin'}</h2><p>{t('profile.role')}</p></div>
            </div>
          </Card>
        </aside>
      </div>
    </div>
  );
}

export default ProfilePage;
