import { Link } from '@tanstack/react-router';
import { Activity, ChevronRight, Gauge, KeyRound, Layers3, ListChecks, Server, Settings2, ShieldCheck, UserRound, X } from 'lucide-react';
import { useI18n } from '../../i18n';

const groups = [
  ['nav.infrastructure', [
    ['/', 'console.overviewNav', Gauge],
    ['/nodes', 'nav.nodes', Server],
    ['/monitoring', 'nav.monitoring', Activity],
    ['/compatibility', 'nav.compatibility', ShieldCheck],
  ]],
  ['nav.security', [
    ['/templates', 'nav.templates', KeyRound],
    ['/logs', 'nav.logs', ListChecks],
  ]],
  ['nav.system', [
    ['/settings', 'nav.settings', Settings2],
    ['/profile', 'nav.profile', UserRound],
  ]],
];

export function Sidebar({ className = '', onNavigate, onClose, isMobile = false }) {
  const { t } = useI18n();
  return (
    <aside className={`console-rail ${isMobile ? 'console-rail-mobile' : ''} ${className}`}>
      <div className="console-brand">
        <Link to="/" onClick={onNavigate} className="flex min-w-0 items-center gap-3">
          <span className="console-mark"><Layers3 aria-hidden="true" /></span>
          <span>{t('app.name')}</span>
        </Link>
        {onClose && <button type="button" onClick={onClose} className="console-drawer-close" aria-label={t('common.close')}><X className="size-4" /></button>}
      </div>
      <nav className="console-navigation" aria-label={t('console.navigation')}>
        {groups.map(([title, links]) => (
          <div key={title} className="console-nav-group">
            <p>{t(title)}</p>
            {links.map(([url, label, Icon]) => (
              <Link key={url} to={url} onClick={onNavigate} activeOptions={{ exact: url === '/' }}
                className="console-nav-link" activeProps={{ className: 'is-current' }}>
                <Icon aria-hidden="true" />
                <span>{t(label)}</span>
                <ChevronRight className="console-nav-arrow" aria-hidden="true" />
              </Link>
            ))}
          </div>
        ))}
      </nav>
    </aside>
  );
}

export default Sidebar;
