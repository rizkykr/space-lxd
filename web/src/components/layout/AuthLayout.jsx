import { Box, Layers3, Server } from 'lucide-react';
import { useI18n } from '../../i18n';

export function AuthLayout({ children, setup = false }) {
  const { t } = useI18n();
  return (
    <main className={`console-auth ${setup ? 'console-auth-setup' : ''}`}>
      <aside className="console-auth-sidebar">
        <div className="console-auth-brand"><span className="console-mark"><Layers3 aria-hidden="true" /></span>{t('app.name')}</div>
        <div className="console-auth-intro">
          <div className="console-auth-glyphs" aria-hidden="true"><Server /><span /><Box /></div>
          <p>{t('console.authDescription')}</p>
        </div>
      </aside>
      <div className="console-auth-form">{children}</div>
    </main>
  );
}
