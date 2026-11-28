import React, { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Card, Badge, Select } from '../components/ui/primitives';
import { useI18n } from '../i18n';

export function AuditLogsPage() {
  const { t } = useI18n();
  const [filterAction, setFilterAction] = useState('ALL');

  const { data: logs = [] } = useQuery({
    queryKey: ['audit-logs'],
    queryFn: () => fetch('/api/logs').then(r => r.json()).then(d => (Array.isArray(d) ? d : [])),
    staleTime: 10_000,
  });

  const uniqueActions = ['ALL', ...Array.from(new Set(logs.map(l => l.action)))];

  const visibleLogs = filterAction === 'ALL' ? logs : logs.filter(log => log.action === filterAction);

  return (
    <div className="console-page">
      <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-4">
        <div>
          <h1 className="console-page-title">
            {t('logs.title')}
          </h1>
          <p className="console-page-description">{t('logs.subtitle')}</p>
        </div>

        <Select
          aria-label={t('logs.action')}
          value={filterAction}
          onChange={e => setFilterAction(e.target.value)}
          className="w-full sm:w-auto"
        >
          {uniqueActions.map(act => (
            <option key={act} value={act}>
              {act === 'ALL' ? t('logs.allActions', { n: logs.length }) : act}
            </option>
          ))}
        </Select>
      </div>

      <section aria-label={t('logs.title')} className="workspace-stack">
        {visibleLogs.length === 0 ? <Card className="workspace-panel">{t('logs.empty')}</Card> : (
          <ol className="workspace-events">
            {visibleLogs.map(({ id, action, target, detail, created_at }) => {
              return (
                <li key={id} className="workspace-event">
                  <div className="workspace-event-meta">
                    <time dateTime={created_at}>{created_at ? new Date(created_at).toLocaleString() : '—'}</time>
                    <span>#{id}</span>
                  </div>
                  <Card className="workspace-event-content">
                    <div><h2>{target || '—'}</h2><Badge variant="secondary">{action}</Badge></div>
                    {detail && <p>{detail}</p>}
                  </Card>
                </li>
              );
            })}
          </ol>
        )}
      </section>
    </div>
  );
}

export default AuditLogsPage;
