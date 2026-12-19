import { Disclosure } from '../components/ui/workspace';
import { DataError, PageSkeleton } from '../components/ui/loading';
import { useState } from 'react';
import { Link } from '@tanstack/react-router';
import { Activity, ArrowRight, Box, Cpu, HardDrive, Layers3, MemoryStick, Plus, Search, Server } from 'lucide-react';
import { Badge, Button, Card, CardHeader, CardTitle, Input, Table } from '../components/ui/primitives';
import { useOutletContext } from '../utils/outletContext';
import { useI18n } from '../i18n';

export function DashboardPage() {
  const { nodes, clusterPending, clusterError, retryCluster, connected, onOpenAddNode, onOpenCreateLXD } = useOutletContext();
  const { t } = useI18n();
  const [search, setSearch] = useState('');
  const query = search.trim().toLowerCase();
  const visible = [];
  let total = 0, running = 0, matches = 0;
  for (const node of nodes) {
    const hostMatches = !query || node.name?.toLowerCase().includes(query);
    for (const instance of node.instances ?? []) {
      total++;
      if (instance.status?.toLowerCase() === 'running') running++;
      if (!hostMatches && !instance.name?.toLowerCase().includes(query) && !instance.ipv4?.toLowerCase().includes(query)) continue;
      matches++;
      if (visible.length < 12) visible.push({ instance, node });
    }
  }
  const online = nodes.filter(node => node.status === 'online');
  const resources = online.reduce((sum, node) => ({
    cpu: sum.cpu + (node.cpu_usage_pct || 0),
    ram: sum.ram + (node.ram_used_mb || 0),
    ramTotal: sum.ramTotal + (node.ram_total_mb || 0),
    disk: sum.disk + (node.storage_used_gb || 0),
    diskTotal: sum.diskTotal + (node.storage_total_gb || 0),
  }), { cpu: 0, ram: 0, ramTotal: 0, disk: 0, diskTotal: 0 });
  const metrics = [
    [Server, 'dash.activeNodes', `${online.length} / ${nodes.length}`],
    [Layers3, 'dash.totalLxds', total],
    [Activity, 'common.running', running],
  ];
  const capacity = [
    [Cpu, 'console.cpu', resources.cpu, online.length, null],
    [MemoryStick, 'console.memory', resources.ram, resources.ramTotal, 1024],
    [HardDrive, 'console.storage', resources.disk, resources.diskTotal, 1],
  ];

  if (clusterPending) return <PageSkeleton kind="overview" />;
  if (clusterError) return <DataError retry={retryCluster} />;

  return (
    <div className="console-overview">
      <section className="console-hero" aria-labelledby="overview-title">
        <div className="console-hero-main">
          <div className="console-feed" role="status"><span data-connected={connected} />{t(connected ? 'console.connected' : 'console.disconnected')}</div>
          <h1 id="overview-title">{t('console.overview')}</h1>

          <div className="console-hero-actions">
            <Button variant="hero" onClick={() => onOpenCreateLXD()}><Plus data-icon="inline-start" />{t('dash.createLxd')}</Button>
            <Button variant="heroOutline" onClick={onOpenAddNode}><Server data-icon="inline-start" />{t('dash.addNode')}</Button>
          </div>
        </div>
      </section>

      <div className="console-metric-grid console-summary-metrics">
        {metrics.map(([Icon, label, value]) => (
          <Card key={label} className="console-metric">
            <div><p>{t(label)}</p><strong>{connected || nodes.length ? value : '—'}</strong></div>
            <span className="console-metric-icon"><Icon aria-hidden="true" /></span>
          </Card>
        ))}
      </div>

      <div className="console-workspace">
        <Card className="console-inventory">
          <CardHeader className="console-panel-heading">
            <div><CardTitle>{t('console.inventory')}</CardTitle></div>
            <div className="console-search"><Search aria-hidden="true" /><Input type="search" aria-label={t('console.search')} placeholder={t('console.search')} value={search} onChange={event => setSearch(event.target.value)} /></div>
          </CardHeader>
          {visible.length ? <>
            <Table>
              <thead><tr><th scope="col">{t('console.instance')}</th><th scope="col" className="console-inventory-desktop">{t('console.host')}</th><th scope="col" className="console-inventory-desktop">{t('console.address')}</th><th scope="col">{t('console.status')}</th></tr></thead>
              <tbody>{visible.map(({ instance, node }) => (
                <tr key={`${node.id}/${instance.name}`}>
                  <th scope="row"><Link to="/lxds/$nodeId/$lxdName" params={{ nodeId: node.id, lxdName: instance.name }}><Box aria-hidden="true" />{instance.name}</Link>
                    <small className="console-inventory-mobile">{node.name}{instance.ipv4 && instance.ipv4 !== '—' ? ` · ${instance.ipv4}` : ''}</small>
                  </th>
                  <td className="console-inventory-desktop">{node.name}</td><td className="console-inventory-desktop font-mono">{instance.ipv4 || '—'}</td>
                  <td><Badge variant={instance.status?.toLowerCase() === 'running' ? 'success' : 'outline'}>{instance.status?.toLowerCase() === 'running' ? t('common.running') : instance.status?.toLowerCase() === 'stopped' ? t('common.stopped') : instance.status || '—'}</Badge></td>
                </tr>
              ))}</tbody>
            </Table>
            {matches > visible.length && <p className="console-table-note">{t('console.showing', { shown: visible.length, total: matches })}</p>}
          </> : <div className="console-empty"><Box aria-hidden="true" /><p>{t(search ? 'console.noMatches' : connected ? 'console.noInstances' : 'console.awaiting')}</p></div>}
        </Card>

        <Disclosure label={t('console.capacity')}>
          <div className="console-capacity-content">
            {capacity.map(([Icon, title, used, total, divisor]) => {
              const percent = total > 0 ? Math.round((used / total) * (divisor ? 100 : 1)) : null;
              return <div className="console-resource" key={title}>
                <div><span><Icon aria-hidden="true" />{t(title)}</span><strong>{percent === null ? '—' : `${percent}%`}</strong></div>
                <progress aria-label={t(title)} max={100} value={Math.max(0, Math.min(100, percent ?? 0))} />
                {divisor && total > 0 && <small>{(used / divisor).toFixed(1)} / {(total / divisor).toFixed(1)} GB</small>}
              </div>;
            })}
            <Link to="/monitoring" className="console-panel-link">{t('dash.openTelemetry')}<ArrowRight aria-hidden="true" /></Link>
          </div>
        </Disclosure>
      </div>
    </div>
  );
}

export default DashboardPage;
