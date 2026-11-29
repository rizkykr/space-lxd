import { DataError, PageSkeleton } from '../components/ui/loading';
import { useState } from 'react';
import { Link } from '@tanstack/react-router';
import { Activity, ArrowDownRight, ArrowRight, Box, Cpu, HardDrive, Layers3, MemoryStick, Plus, Search, Server } from 'lucide-react';
import { Badge, Button, Card, CardContent, CardHeader, CardTitle, Input, Table } from '../components/ui/primitives';
import { useOutletContext } from '../utils/outletContext';
import { useI18n } from '../i18n';

export function DashboardPage() {
  const { nodes, clusterPending, clusterError, retryCluster, connected, onOpenAddNode, onOpenCreateLXD } = useOutletContext();
  const { t } = useI18n();
  const [search, setSearch] = useState('');
  const instances = nodes.flatMap(node => (node.instances ?? []).map(instance => ({ instance, node })));
  const running = instances.filter(({ instance }) => instance.status?.toLowerCase() === 'running').length;
  const online = nodes.filter(node => node.status === 'online');
  const resources = online.reduce((sum, node) => ({
    cpu: sum.cpu + (node.cpu_usage_pct || 0),
    ram: sum.ram + (node.ram_used_mb || 0),
    ramTotal: sum.ramTotal + (node.ram_total_mb || 0),
    disk: sum.disk + (node.storage_used_gb || 0),
    diskTotal: sum.diskTotal + (node.storage_total_gb || 0),
  }), { cpu: 0, ram: 0, ramTotal: 0, disk: 0, diskTotal: 0 });
  const query = search.trim().toLowerCase();
  const visible = instances.filter(({ instance, node }) =>
    [instance.name, instance.ipv4, node.name].some(value => value?.toLowerCase().includes(query)));
  const metrics = [
    [Server, 'dash.activeNodes', `${online.length} / ${nodes.length}`, 'nav.nodes'],
    [Layers3, 'dash.totalLxds', instances.length, 'console.inventory'],
    [Activity, 'common.running', running, 'console.runningNote'],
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
          <p>{t('console.overviewDescription')}</p>
          <div className="console-hero-actions">
            <Button variant="hero" onClick={onOpenCreateLXD}><Plus data-icon="inline-start" />{t('dash.createLxd')}</Button>
            <Button variant="heroOutline" onClick={onOpenAddNode}><Server data-icon="inline-start" />{t('dash.addNode')}</Button>
          </div>
        </div>
        <div className="console-hero-diagram" aria-hidden="true">
          <div className="console-diagram-core"><Layers3 /></div>
          <div className="console-diagram-line" />
          <div className="console-diagram-branches"><Server /><Box /><Cpu /></div>
        </div>
      </section>

      <div className="console-metric-grid">
        {metrics.map(([Icon, label, value, detail]) => (
          <Card key={label} className="console-metric">
            <div><p>{t(label)}</p><strong>{connected || nodes.length ? value : '—'}</strong><small>{t(detail)}</small></div>
            <span className="console-metric-icon"><Icon aria-hidden="true" /></span>
          </Card>
        ))}
      </div>

      <div className="console-workspace">
        <Card className="console-inventory">
          <CardHeader className="console-panel-heading">
            <div><CardTitle>{t('console.inventory')}</CardTitle><p>{t('console.inventoryDescription')}</p></div>
            <div className="console-search"><Search aria-hidden="true" /><Input type="search" aria-label={t('console.search')} placeholder={t('console.search')} value={search} onChange={event => setSearch(event.target.value)} /></div>
          </CardHeader>
          {visible.length ? <>
            <Table>
              <thead><tr><th scope="col">{t('console.instance')}</th><th scope="col" className="console-inventory-desktop">{t('console.host')}</th><th scope="col" className="console-inventory-desktop">{t('console.address')}</th><th scope="col">{t('console.status')}</th></tr></thead>
              <tbody>{visible.slice(0, 12).map(({ instance, node }) => (
                <tr key={`${node.id}/${instance.name}`}>
                  <th scope="row"><Link to="/lxds/$nodeId/$lxdName" params={{ nodeId: node.id, lxdName: instance.name }}><Box aria-hidden="true" />{instance.name}</Link>
                    <small className="console-inventory-mobile">{node.name}{instance.ipv4 && instance.ipv4 !== '—' ? ` · ${instance.ipv4}` : ''}</small>
                  </th>
                  <td className="console-inventory-desktop">{node.name}</td><td className="console-inventory-desktop font-mono">{instance.ipv4 || '—'}</td>
                  <td><Badge variant={instance.status?.toLowerCase() === 'running' ? 'success' : 'outline'}>{instance.status?.toLowerCase() === 'running' ? t('common.running') : instance.status?.toLowerCase() === 'stopped' ? t('common.stopped') : instance.status || '—'}</Badge></td>
                </tr>
              ))}</tbody>
            </Table>
            {visible.length > 12 && <p className="console-table-note">{t('console.showing', { shown: 12, total: visible.length })}</p>}
          </> : <div className="console-empty"><Box aria-hidden="true" /><p>{t(search ? 'console.noMatches' : connected ? 'console.noInstances' : 'console.awaiting')}</p></div>}
        </Card>

        <Card className="console-capacity">
          <CardHeader className="console-panel-heading">
            <div><CardTitle>{t('console.capacity')}</CardTitle><p>{t('console.capacityDescription')}</p></div>
            <ArrowDownRight aria-hidden="true" className="size-4 text-muted-foreground" />
          </CardHeader>
          <CardContent className="console-capacity-content">
            {capacity.map(([Icon, title, used, total, divisor]) => {
              const percent = total > 0 ? Math.round((used / total) * (divisor ? 100 : 1)) : null;
              return <div className="console-resource" key={title}>
                <div><span><Icon aria-hidden="true" />{t(title)}</span><strong>{percent === null ? '—' : `${percent}%`}</strong></div>
                <progress aria-label={t(title)} max={100} value={Math.max(0, Math.min(100, percent ?? 0))} />
                {divisor && total > 0 && <small>{(used / divisor).toFixed(1)} / {(total / divisor).toFixed(1)} GB</small>}
              </div>;
            })}
            <Link to="/monitoring" className="console-panel-link">{t('dash.openTelemetry')}<ArrowRight aria-hidden="true" /></Link>
          </CardContent>
        </Card>
      </div>
    </div>
  );
}

export default DashboardPage;
