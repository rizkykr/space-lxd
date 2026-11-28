import React, { useState } from 'react';
import { useForm } from '@tanstack/react-form';
import { Card, Button, Input } from '../components/ui/primitives';
import { useI18n } from '../i18n';
import { AlertCircle, Loader2 } from 'lucide-react';

export function LoginPage({ onLoginSuccess }) {
  const { t } = useI18n();
  const [error, setError] = useState('');
  const [loading, setLoading] = useState(false);

  const form = useForm({
    defaultValues: { username: '', password: '' },
    onSubmit: async ({ value }) => {
      setError('');
      setLoading(true);
      try {
        const res = await fetch('/api/auth/login', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(value) });
        if (res.ok) { const data = await res.json(); onLoginSuccess(data.token, data.user); }
        else { const errText = await res.text(); setError(errText || t('auth.login.incorrect')); }
      } catch (e) { setError(t('auth.login.errConn', { msg: e.message })); }
      finally { setLoading(false); }
    },
  });

  const handleSubmit = (e) => {
    e.preventDefault();
    form.handleSubmit();
  };

  return (
    <div className="min-h-screen bg-background text-foreground flex items-center justify-center p-4">
      <Card className="max-w-md w-full p-6 sm:p-8 space-y-6 shadow-2xl border-border">
        <div className="text-center space-y-2 pt-2">
          <div className="inline-flex items-center justify-center size-12 rounded-2xl bg-primary/10 border border-primary/20 text-primary text-2xl shadow">
            🪐
          </div>
          <h1 className="text-xl font-bold text-foreground tracking-tight">
            {t('auth.login.title')}
          </h1>
          <p className="text-xs text-muted-foreground">
            {t('auth.login.subtitle')}
          </p>
        </div>

        <form onSubmit={handleSubmit} className="space-y-4 text-xs font-mono">
          {error && (
            <div className="p-3 bg-destructive/10 border border-destructive/30 text-destructive rounded-lg flex items-center gap-2">
              <AlertCircle className="size-4 shrink-0" />
              <span>{error}</span>
            </div>
          )}

          <div>
            <label htmlFor="login-username" className="block text-foreground font-medium mb-1">
              {t('auth.login.username')}
            </label>
            <form.Field name="username">
              {(field) => (
                <Input
                  id="login-username"
                  type="text"
                  value={field.state.value}
                  onBlur={field.handleBlur}
                  onChange={(e) => field.handleChange(e.target.value)}
                  placeholder="admin"
                  required
                />
              )}
            </form.Field>
          </div>
          <div>
            <label htmlFor="login-password" className="block text-foreground font-medium mb-1">
              {t('auth.login.password')}
            </label>
            <form.Field name="password">
              {(field) => (
                <Input
                  id="login-password"
                  type="password"
                  value={field.state.value}
                  onBlur={field.handleBlur}
                  onChange={(e) => field.handleChange(e.target.value)}
                  placeholder="••••••••"
                  required
                />
              )}
            </form.Field>
          </div>

          <Button type="submit" className="w-full font-semibold" disabled={loading}>
            {loading ? (
              <>
                <Loader2 className="size-4 animate-spin mr-2" />
                <span>{t('common.loading')}</span>
              </>
            ) : (
              <span>{t('auth.login.signIn')}</span>
            )}
          </Button>
        </form>
      </Card>
    </div>
  );
}

export default LoginPage;
