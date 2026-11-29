import React, { useState } from 'react';
import { apiQuery } from '../utils/queries';
import { DataError, SkeletonRows } from '../components/ui/loading';
import { useQuery } from '@tanstack/react-query';
import { Card, Badge, Select, Table } from '../components/ui/primitives';
import { useI18n } from '../i18n';

export function AuditLogsPage() {
  const { t } = useI18n();
  const [filterAction, setFilterAction] = useState('ALL');

  const logsQuery = useQuery(apiQuery(['audit-logs'], '/api/logs', { staleTime: 10_000 }));
  const logs = Array.isArray(logsQuery.data) ? logsQuery.data : [];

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
          disabled={!logsQuery.data}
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

      {logsQuery.isPending ? <Card><SkeletonRows audit /></Card> : !logsQuery.data && logsQuery.isError ? <DataError retry={logsQuery.refetch} /> : <Card className="refine-audit">
        <Table aria-label={t('logs.title')}>
          <thead><tr>
            {['timestamp', 'action', 'target', 'detail'].map(key => <th scope="col" key={key} className={key === 'detail' ? 'refine-audit-detail' : undefined}>{t(`logs.${key}`)}</th>)}
          </tr></thead>
          <tbody>
            {visibleLogs.map(({ id, action, target, detail, created_at }) => (
              <tr key={id}>
                <td><time dateTime={created_at}>{created_at ? new Date(created_at).toLocaleString() : '—'}</time></td>
                <td><Badge variant="secondary">{action}</Badge></td>
                <th scope="row">
                  {target || '—'}
                  {detail && <span className="refine-audit-inline-detail">{detail}</span>}
                </th>
                <td className="refine-audit-detail">{detail || '—'}</td>
              </tr>
            ))}
            {visibleLogs.length === 0 && <tr><td colSpan={4}>{t('logs.empty')}</td></tr>}
          </tbody>
        </Table>
      </Card>}
    </div>
  );
}

export default AuditLogsPage;
