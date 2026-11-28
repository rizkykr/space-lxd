import React, { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { createColumnHelper, useTable, flexRender } from '@tanstack/react-table';
import { createCoreRowModel, createFilteredRowModel } from '@tanstack/table-core';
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

  const columnHelper = createColumnHelper();
  const columns = [
    columnHelper.accessor('id', {
      header: t('logs.id'),
      cell: i => `#${i.getValue()}`,
    }),
    columnHelper.accessor('action', {
      header: t('logs.action'),
      // Exact match, not the default substring match.
      filterFn: (row, columnId, filterValue) => row.getValue(columnId) === filterValue,
      cell: i => <Badge variant="secondary">{i.getValue()}</Badge>,
    }),
    columnHelper.accessor('target', {
      header: t('logs.target'),
      cell: i => <span className="font-bold text-foreground">{i.getValue()}</span>,
    }),
    columnHelper.accessor('detail', {
      header: t('logs.detail'),
      cell: i => <span className="text-muted-foreground">{i.getValue() || ''}</span>,
    }),
    columnHelper.accessor('created_at', {
      header: t('logs.timestamp'),
      cell: i => {
        const v = i.getValue();
        return <span className="text-muted-foreground">{v ? new Date(v).toLocaleString() : '—'}</span>;
      },
    }),
  ];

  const table = useTable({
    data: logs,
    columns,
    getCoreRowModel: createCoreRowModel(),
    getFilteredRowModel: createFilteredRowModel(),
    state: { columnFilters: filterAction === 'ALL' ? [] : [{ id: 'action', value: filterAction }] },
    onColumnFiltersChange: () => {},
  });

  const rows = table.getRowModel().rows;

  return (
    <div className="space-y-6">
      <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-4">
        <div>
          <h1 className="text-xl sm:text-2xl font-bold text-foreground tracking-tight">
            {t('logs.title')}
          </h1>
          <p className="text-xs text-muted-foreground mt-1">{t('logs.subtitle')}</p>
        </div>

        <Select
          value={filterAction}
          onChange={e => setFilterAction(e.target.value)}
          className="w-full sm:w-auto"
        >
          {uniqueActions.map(act => (
            <option key={act} value={act}>
              {act === 'ALL' ? `🌐 ${t('logs.allActions', { n: logs.length })}` : act}
            </option>
          ))}
        </Select>
      </div>

      <Card className="overflow-hidden font-mono text-xs">
        <div className="overflow-x-auto">
          <table className="w-full text-left border-collapse">
            <thead>
              <tr className="border-b border-border text-[11px] text-muted-foreground uppercase tracking-wider bg-background">
                {table.getHeaderGroups()[0].headers.map(header => (
                  <th key={header.id} className="py-3 px-4">
                    {flexRender(header.column.columnDef.header, header.getContext())}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody className="divide-y divide-border">
              {rows.length === 0 ? (
                <tr>
                  <td colSpan="5" className="text-center py-10 text-muted-foreground">
                    {t('logs.empty')}
                  </td>
                </tr>
              ) : (
                rows.map(row => (
                  <tr key={row.id} className="hover:bg-accent/50 transition">
                    {row.getAllCells().map(cell => (
                      <td key={cell.id} className="py-3 px-4">{flexRender(cell.column.columnDef.cell, cell.getContext())}</td>
                    ))}
                  </tr>
                ))
              )}
            </tbody>
          </table>
        </div>
      </Card>
    </div>
  );
}

export default AuditLogsPage;
