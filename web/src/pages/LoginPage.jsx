import React, { useState } from 'react';
import { useForm } from '@tanstack/react-form';
import { Card, Button, Field, FieldLabel, Input } from '../components/ui/primitives';
import { AuthLayout } from '../components/layout/AuthLayout';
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
    <AuthLayout>
      <Card className="workspace-signin">
        <header className="workspace-signin-heading">
          <h1 className="console-auth-title">
            {t('auth.login.title')}
          </h1>
          <p className="text-sm text-muted-foreground">
            {t('auth.login.subtitle')}
          </p>
        </header>

        <form onSubmit={handleSubmit} className="flex flex-col gap-5">
          {error && (
            <div role="alert" className="p-3 bg-destructive/10 border border-destructive/30 text-destructive rounded-lg flex items-center gap-2">
              <AlertCircle className="size-4 shrink-0" />
              <span>{error}</span>
            </div>
          )}

          <Field>
            <FieldLabel htmlFor="login-username">
              {t('auth.login.username')}
            </FieldLabel>
            <form.Field name="username">
              {(field) => (
                <Input
                  id="login-username"
                  autoComplete="username"
                  type="text"
                  value={field.state.value}
                  onBlur={field.handleBlur}
                  onChange={(e) => field.handleChange(e.target.value)}
                  placeholder="admin"
                  required
                />
              )}
            </form.Field>
          </Field>
          <Field>
            <FieldLabel htmlFor="login-password">
              {t('auth.login.password')}
            </FieldLabel>
            <form.Field name="password">
              {(field) => (
                <Input
                  id="login-password"
                  autoComplete="current-password"
                  type="password"
                  value={field.state.value}
                  onBlur={field.handleBlur}
                  onChange={(e) => field.handleChange(e.target.value)}
                  placeholder="••••••••"
                  required
                />
              )}
            </form.Field>
          </Field>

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
    </AuthLayout>
  );
}

export default LoginPage;
