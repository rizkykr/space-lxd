import { useQuery, useQueryClient } from '@tanstack/react-query';
import { nodeActionQuery } from '../utils/queries';
import { DataError, PageSkeleton, FormSkeleton, SkeletonRows, Skeleton } from '../components/ui/loading';
import React, { useState, useEffect, useRef, useId } from 'react';
import { useOutletContext } from '../utils/outletContext';
import { useParams, useNavigate } from '@tanstack/react-router';
import { EntityBackLink, EntityMenu, FactPanel, SectionTabs, SectionTabPanel } from '../components/ui/workspace';
import { DropdownMenuItem } from '../components/ui/dropdown-menu';
import { Card, Button, Badge, Field, FieldLabel, Input, Select } from '../components/ui/primitives';
import { formatByteRate, instanceRates } from '../utils/instanceTelemetry';
import { SVGSparklineChart } from '../utils/SVGSparklineChart';
import { EmbeddedTerminal } from '../components/terminal/EmbeddedTerminal';
import { ConfirmDialog } from '../components/modals/ConfirmDialog';
import { Activity, Camera, Play, Square, RotateCcw, Trash2, Info, Terminal, Loader2, Save, Sliders } from 'lucide-react';
import { useI18n } from '../i18n';

export function LXDDetailPage() {
  const { nodeId, lxdName } = useParams({ strict: false });
  const navigate = useNavigate();
  const { nodes, clusterPending, clusterError, retryCluster, clusterSampleAt, connected, addToast } = useOutletContext();
  const { t, lang } = useI18n();

  const tabsId = useId();
  const [activeTab, setActiveTab] = useState('overview');
  const [terminalOpened, setTerminalOpened] = useState(false);
  const instanceMenu = useRef(null);
  const selectSection = (section) => {
    if (section === 'terminal') setTerminalOpened(true);
    setActiveTab(section);
  };
  const [loadingAction, setLoadingAction] = useState('');
  const [confirmModal, setConfirmModal] = useState({ isOpen: false, title: '', message: '', onConfirm: null });

  const targetNode = nodes.find(n => n.id === nodeId) || null;
  const lxds = targetNode?.instances || [];
  const lxdItem = lxds.find(i => i.name === lxdName) || null; // no fabricated instance

  const isRunning = lxdItem?.status?.toLowerCase() === 'running';
  const isFrozen = lxdItem?.status?.toLowerCase() === 'frozen';

  const instanceKey = `${nodeId}/${lxdName}`;
  const sample = lxdItem?.telemetry;
  const baseline = lxdItem?.previous_telemetry;
  const memorySampleAt = sample?.sampled_at_ms ?? clusterSampleAt;
  const memoryMB = lxdItem?.ram_used_mb;
  const memoryAvailable = connected && targetNode?.status === 'online' && isRunning && Number.isFinite(memoryMB) && memoryMB > 0;
  const [memorySeries, setMemorySeries] = useState({ key: '', points: [] });
  const memoryPoints = memorySeries.key === instanceKey && memoryAvailable ? memorySeries.points : [];

  useEffect(() => {
    if (!memoryAvailable) {
      setMemorySeries(previous => previous.points.length ? { key: instanceKey, points: [] } : previous);
      return;
    }
    setMemorySeries(previous => ({
      key: instanceKey,
      points: [...(previous.key === instanceKey ? previous.points.slice(-59) : []), memoryMB],
    }));
  }, [instanceKey, memoryMB, memoryAvailable, memorySampleAt]);

  const telemetryLive = connected && targetNode?.status === 'online' && isRunning;
  const [rateSeries, setRateSeries] = useState(null);
  const rates = telemetryLive && sample && rateSeries?.key === instanceKey ? rateSeries : null;

  useEffect(() => {
    if (!telemetryLive || !sample) {
      setRateSeries(null);
      return;
    }
    setRateSeries(previous => {
      const last = previous?.key === instanceKey ? previous : null;
      if (last?.sample.sampled_at_ms === sample.sampled_at_ms) return previous;
      const calculated = instanceRates(baseline ?? last?.sample, sample);
      const append = (metric) => calculated?.[metric] == null
        ? []
        : [...(last?.[metric].slice(-59) ?? []), calculated[metric]];
      return { key: instanceKey, sample, cpu: append('cpu'), rx: append('rx'), tx: append('tx') };
    });
  }, [telemetryLive, instanceKey, baseline, sample]);

  const cards = [
    { label: 'console.instanceCPU', points: rates?.cpu ?? [], available: telemetryLive && sample?.cpu_usage_ns != null, min: 100,
      value: rates?.cpu.at(-1)?.toLocaleString(lang, { maximumFractionDigits: 1 }), unit: '%' },
    { label: 'console.instanceMemory', points: memoryPoints, available: memoryAvailable, min: lxdItem?.ram_limit_mb || 1,
      value: memoryAvailable ? memoryMB.toLocaleString(lang) : null, unit: ' MB' },
    { label: 'console.instanceRX', points: rates?.rx ?? [], available: telemetryLive && sample?.rx_bytes != null, min: 1,
      value: rates?.rx.length ? formatByteRate(rates.rx.at(-1), lang) : null },
    { label: 'console.instanceTX', points: rates?.tx ?? [], available: telemetryLive && sample?.tx_bytes != null, min: 1,
      value: rates?.tx.length ? formatByteRate(rates.tx.at(-1), lang) : null },
  ];

  const [configForm, setConfigForm] = useState({
    ram_gb: lxdItem?.ram_limit_mb ? Math.max(1, Math.round(lxdItem.ram_limit_mb / 1024)) : 2,
    cpu_cores: lxdItem?.cpu_cores || 2,
    autostart: lxdItem ? lxdItem.autostart !== false : true
  });

  const [snapConfig, setSnapConfig] = useState({
    enabled: false,
    schedule_cron: '0 0 * * *',
    retention_days: 7
  });
  const queryClient = useQueryClient();
  const snapshotOptions = nodeActionQuery(nodeId, 'get_snapshots', { name: lxdName });
  const snapshotQuery = useQuery({ ...snapshotOptions, enabled: Boolean(lxdItem) && activeTab === 'snapshots' });
  const snapshots = Array.isArray(snapshotQuery.data?.snapshots) ? snapshotQuery.data.snapshots : [];
  const refreshSnapshots = () => queryClient.invalidateQueries({ queryKey: snapshotOptions.queryKey });
  const [newSnapName, setNewSnapName] = useState('');

  // sync config form once the real instance data arrives
  useEffect(() => {
    if (lxdItem) {
      setConfigForm({
        ram_gb: lxdItem.ram_limit_mb ? Math.max(1, Math.round(lxdItem.ram_limit_mb / 1024)) : 2,
        cpu_cores: lxdItem.cpu_cores || 2,
        autostart: lxdItem.autostart !== false
      });
    }
  }, [lxdItem?.name, lxdItem?.ram_limit_mb, lxdItem?.cpu_cores, lxdItem?.autostart]);

  useEffect(() => {
    if (!snapshotQuery.data) return;
    setSnapConfig({
      enabled: !!snapshotQuery.data.enabled,
      schedule_cron: snapshotQuery.data.schedule_cron || '0 0 * * *',
      retention_days: snapshotQuery.data.retention_days || 7,
    });
  }, [snapshotQuery.data]);

  const handleAction = async (action) => {
    setLoadingAction(action);
    try {
      const res = await fetch(`/api/nodes/${nodeId}/action`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ action, name: lxdName })
      });
      if (res.ok) {
        addToast('success', t('detail.actionSuccess', { action, name: lxdName }));
        if (action === 'delete') {
          navigate({ to: `/nodes/${nodeId}` });
        }
      } else {
        addToast('error', await res.text());
      }
    } catch (e) {
      addToast('error', e.message);
    } finally {
      setLoadingAction('');
      setConfirmModal({ isOpen: false, title: '', message: '', onConfirm: null });
    }
  };

  const promptDeleteLXD = () => {
    setConfirmModal({
      isOpen: true,
      title: `${t('detail.deleteLxdTitle')} '${lxdName}'`,
      message: t('detail.deleteLxdMsg', { name: lxdName, node: targetNode?.name || nodeId }),
      requireMatchText: lxdName,
      returnFocus: instanceMenu,
      onConfirm: () => handleAction('delete')
    });
  };

  const handleSaveConfig = async (e) => {
    e.preventDefault();
    setLoadingAction('save_config');
    try {
      const res = await fetch(`/api/nodes/${nodeId}/action`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          action: 'update_config',
          name: lxdName,
          ram_gb: configForm.ram_gb,
          cpu_cores: configForm.cpu_cores,
          autostart: configForm.autostart
        })
      });
      if (res.ok) {
        addToast('success', t('detail.configSaved', { name: lxdName }));
      } else {
        addToast('error', await res.text());
      }
    } catch (e) {
      addToast('error', e.message);
    } finally {
      setLoadingAction('');
    }
  };

  const handleSaveSnapSchedule = async (e) => {
    e.preventDefault();
    setLoadingAction('save_snap_schedule');
    try {
      const res = await fetch(`/api/nodes/${nodeId}/action`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          action: 'update_snapshot_schedule',
          name: lxdName,
          snap_enabled: snapConfig.enabled,
          snap_cron: snapConfig.schedule_cron,
          retention_days: snapConfig.retention_days
        })
      });
      if (res.ok) {
        addToast('success', t('detail.scheduleSaved', { name: lxdName }));
        void refreshSnapshots();
      } else {
        addToast('error', await res.text());
      }
    } catch (e) {
      addToast('error', e.message);
    } finally {
      setLoadingAction('');
    }
  };

  const handleCreateSnapshot = async (e) => {
    e.preventDefault();
    const snapName = newSnapName.trim() || `snap-${Date.now().toString().slice(-6)}`;
    setLoadingAction('create_snapshot');
    try {
      const res = await fetch(`/api/nodes/${nodeId}/action`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ action: 'create_snapshot', name: lxdName, snap_name: snapName })
      });
      if (res.ok) {
        addToast('success', t('detail.snapshotCreated', { name: snapName }));
        setNewSnapName('');
        void refreshSnapshots();
      } else {
        addToast('error', await res.text());
      }
    } catch (e) {
      addToast('error', e.message);
    } finally {
      setLoadingAction('');
    }
  };

  const handleRestoreSnapshot = async (snapName) => {
    setLoadingAction(`restore_${snapName}`);
    try {
      const res = await fetch(`/api/nodes/${nodeId}/action`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ action: 'restore_snapshot', name: lxdName, snap_name: snapName })
      });
      if (res.ok) {
        addToast('success', t('detail.restored', { name: lxdName, snap: snapName }));
      } else {
        addToast('error', await res.text());
      }
    } catch (e) {
      addToast('error', e.message);
    } finally {
      setLoadingAction('');
      setConfirmModal({ isOpen: false, title: '', message: '', onConfirm: null });
    }
  };

  const promptRestoreSnapshot = (snapName) => {
    setConfirmModal({
      isOpen: true,
      title: `${t('detail.restoreTitle')} '${snapName}'`,
      message: t('detail.restoreMsg', { container: lxdName, name: snapName }),
      onConfirm: () => handleRestoreSnapshot(snapName)
    });
  };

  const handleDeleteSnapshot = async (snapName) => {
    setLoadingAction(`delete_${snapName}`);
    try {
      const res = await fetch(`/api/nodes/${nodeId}/action`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ action: 'delete_snapshot', name: lxdName, snap_name: snapName })
      });
      if (res.ok) {
        addToast('success', t('detail.snapshotDeleted', { name: snapName }));
        void refreshSnapshots();
      } else {
        addToast('error', await res.text());
      }
    } catch (e) {
      addToast('error', e.message);
    } finally {
      setLoadingAction('');
      setConfirmModal({ isOpen: false, title: '', message: '', onConfirm: null });
    }
  };

  const promptDeleteSnapshot = (snapName) => {
    setConfirmModal({
      isOpen: true,
      title: `${t('detail.snapDeleteTitle')} '${snapName}'`,
      message: t('detail.snapDeleteMsg', { name: snapName, container: lxdName }),
      onConfirm: () => handleDeleteSnapshot(snapName)
    });
  };

  if (clusterPending) return <PageSkeleton kind="instance" />;
  if (clusterError) return <DataError retry={retryCluster} />;
  if (targetNode?.inventory_pending && !lxdItem) return <PageSkeleton kind="instance" />;
  if (targetNode && (!Array.isArray(targetNode.instances) || targetNode.status === 'offline') && !lxdItem) return <DataError retry={retryCluster} />;

  if (!lxdItem) {
    return (
      <div className="space-y-4">
        <p className="text-sm text-muted-foreground font-mono">{t('detail.notFound', { name: lxdName })}</p>
        <Button variant="outline" size="sm" onClick={() => navigate({ to: `/nodes/${nodeId}` })}>{t('detail.breadcrumbNodes')}</Button>
      </div>
    );
  }

  return (
    <div className="console-page">
      <div className="entity-page-heading">
        <EntityBackLink to="/nodes/$nodeId" params={{ nodeId }}>
          {t('console.backToNode', { name: targetNode?.name || nodeId })}
        </EntityBackLink>
        <div className="refine-entity-header">
          <div className="entity-title-row">
            <div className="entity-rename flex-wrap">
              <h1 className="console-page-title entity-title"><span>{lxdName}</span></h1>
              <Badge variant={isRunning ? 'success' : isFrozen ? 'warning' : 'secondary'}>{lxdItem.status}</Badge>
            </div>
            <EntityMenu onOpen={button => { instanceMenu.current = button; }} label={t('console.instanceActions', { name: lxdName })} loading={Boolean(loadingAction)}>
              <DropdownMenuItem data-destructive disabled={Boolean(loadingAction)} onSelect={promptDeleteLXD}>
                <Trash2 aria-hidden="true" />{t('detail.delete')}
              </DropdownMenuItem>
            </EntityMenu>
          </div>
          <SectionTabs id={tabsId} label={t('console.instanceFacts')} value={activeTab} onChange={selectSection} sections={[
            ['overview', t('detail.tabOverview'), Activity],
            ['details', t('console.instanceFacts'), Info],
            ['config', t('detail.tabConfig'), Sliders],
            ['snapshots', snapshotQuery.data ? t('detail.tabSnapshots', { n: snapshots.length }) : t('detail.snapshotsLabel'), Camera],
            ['terminal', t('console.terminalAction'), Terminal],
          ]} />
          <div role="group" aria-label={t('console.actions')} className="flex w-full flex-wrap items-center gap-2">
              {(isRunning ? [
                ['stop', t('detail.stop'), Square],
                ['restart', t('detail.restart'), RotateCcw],
              ] : [[isFrozen ? 'resume' : 'start', t(isFrozen ? 'detail.resume' : 'detail.start'), Play]])
                .map(([action, label, Icon]) => (
                  <Button type="button" variant="outline" size="sm" className="min-h-11" key={action} disabled={Boolean(loadingAction)} onClick={() => handleAction(action)}>
                    {loadingAction === action ? <Loader2 className="size-4 animate-spin" aria-hidden="true" /> : <Icon className="size-4" aria-hidden="true" />}{label}
                  </Button>
                ))}
            <Button type="button" size="sm" className="min-h-11" onClick={() => selectSection(activeTab === 'terminal' ? 'overview' : 'terminal')} aria-pressed={activeTab === 'terminal'}>
              <Terminal className="size-4" aria-hidden="true" />{t('console.terminalAction')}
            </Button>
          </div>
        </div>
      </div>

      <section className="workspace-content">
          {/* Tab 1: Overview */}
        <SectionTabPanel id={tabsId} section="overview" active={activeTab === 'overview'}>
          {activeTab === 'overview' && (
            <div className="space-y-6">
              <Card className="workspace-panel">
                <h2>{t('detail.telemetry')}</h2>
                <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                  {cards.map(({ label, points, available, min, value, unit }) => (
                    <section key={label} className="min-w-0 rounded-lg border border-border p-3">
                      <div className="flex flex-wrap items-baseline justify-between gap-2">
                        <h3 className="text-sm font-semibold">{t(label)}</h3>
                        {value != null && <strong className="text-sm tabular-nums">{value}{unit}</strong>}
                      </div>
                      {label === 'console.instanceCPU' && <p className="text-xs text-muted-foreground">{t('console.cpuCoreScale')}</p>}
                      {points.length > 0 ? (
                        <SVGSparklineChart points={points} color="hsl(var(--primary))"
                          max={Math.max(min, ...points)} height={120} label={t(label)} />
                      ) : available ? <Skeleton className="mt-2 h-32 w-full" />
                        : <p className="console-empty">{t(label === 'console.instanceMemory' ? 'console.telemetryUnavailable' : 'console.instanceMetricUnavailable')}</p>}
                    </section>
                  ))}
                </div>
              </Card>
            </div>
          )}
        </SectionTabPanel>

          {/* Tab 2: Configuration */}
        <SectionTabPanel id={tabsId} section="config" active={activeTab === 'config'}>
          {activeTab === 'config' && (
            <Card className="workspace-panel">
              <h3 className="text-sm font-bold text-foreground">{t('detail.updateConfig')}</h3>
              <form onSubmit={handleSaveConfig} className="workspace-stack">
                <Field>
                  <FieldLabel htmlFor="config-ram">{t('detail.ramLabel')}</FieldLabel>
                  <Input
                    type="number"
                    id="config-ram"
                    min="1"
                    max="64"
                    value={configForm.ram_gb}
                    onChange={e => setConfigForm({ ...configForm, ram_gb: parseInt(e.target.value) || 1 })}
                  />
                </Field>
                <Field>
                  <FieldLabel htmlFor="config-cpu">{t('detail.cpuLabel')}</FieldLabel>
                  <Input
                    type="number"
                    id="config-cpu"
                    min="1"
                    max="32"
                    value={configForm.cpu_cores}
                    onChange={e => setConfigForm({ ...configForm, cpu_cores: parseInt(e.target.value) || 1 })}
                  />
                </Field>
                <div className="flex items-center gap-3 pt-2">
                  <input
                    type="checkbox"
                    id="autostart_chk"
                    checked={configForm.autostart}
                    onChange={e => setConfigForm({ ...configForm, autostart: e.target.checked })}
                    className="accent-primary"
                  />
                  <label htmlFor="autostart_chk" className="text-xs text-foreground cursor-pointer font-medium">
                    {t('detail.autostartLabel')}
                  </label>
                </div>
                <Button type="submit" disabled={loadingAction === 'save_config'}>
                  {loadingAction === 'save_config' && <Loader2 className="size-3.5 animate-spin mr-1.5" />}
                  <span>{loadingAction === 'save_config' ? t('detail.saving') : t('detail.saveConfig')}</span>
                </Button>
              </form>
            </Card>
          )}
        </SectionTabPanel>


          {/* Tab 3: Automated Snapshots Schedule & Easy Restore */}
        <SectionTabPanel id={tabsId} section="snapshots" active={activeTab === 'snapshots'}>
          {activeTab === 'snapshots' && (snapshotQuery.isPending ? (
            <div className="workspace-stack">
              <Card className="workspace-panel"><Skeleton className="h-6 w-1/2" /><SkeletonRows /></Card>
              <Card className="workspace-panel"><FormSkeleton /></Card>
            </div>
          ) : !snapshotQuery.data && snapshotQuery.isError ? <DataError retry={snapshotQuery.refetch} /> : (
            <div className="workspace-stack">
              <Card className="workspace-panel">
                <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-4 border-b border-border pb-3">
                  <div>
                    <h3 className="text-sm font-bold text-foreground">{t('detail.manualSnapshot')}</h3>
                    <p className="text-xs text-muted-foreground">{t('detail.manualSnapshotDesc')}</p>
                  </div>

                  <form onSubmit={handleCreateSnapshot} className="workspace-inline-form">
                    <Input
                      type="text"
                      aria-label={t('detail.manualSnapshot')}
                      placeholder={t('detail.snapPlaceholder')}
                      value={newSnapName}
                      onChange={e => setNewSnapName(e.target.value)}
                      className="min-w-0 flex-1"
                    />
                    <Button type="submit" size="sm" disabled={loadingAction === 'create_snapshot'}>
                      {loadingAction === 'create_snapshot' && <Loader2 className="size-3.5 animate-spin mr-1.5" />}
                      <span>{loadingAction === 'create_snapshot' ? t('detail.snapCreating') : t('detail.snapNow')}</span>
                    </Button>
                  </form>
                </div>

                <div className="space-y-2 pt-1">
                  <h4 className="text-xs font-bold text-muted-foreground uppercase tracking-wider font-mono">
                    {t('detail.snapList', { n: snapshots.length })}
                  </h4>

                  {snapshots.length === 0 ? (
                    <div className="p-8 text-center text-xs font-mono text-muted-foreground border border-dashed border-border rounded-lg">
                      {t('detail.noSnapshots')}
                    </div>
                  ) : (
                    <div className="divide-y divide-border border border-border rounded-md overflow-hidden">
                      {snapshots.map((s, i) => (
                        <div key={i} className="p-3.5 bg-card hover:bg-accent/40 transition flex flex-col sm:flex-row sm:items-center justify-between gap-3 font-mono text-xs">
                          <div className="space-y-0.5">
                            <p className="text-foreground font-bold flex items-center gap-2">
                              <span>📸 {s.name}</span>
                            </p>
                            <p className="text-[11px] text-muted-foreground">{t('detail.snapCreated', { date: s.created_at ? new Date(s.created_at).toLocaleString() : '' })}</p>
                          </div>

                          <div className="flex items-center gap-2 font-sans shrink-0">
                            <Button size="sm" variant="outline" onClick={() => promptRestoreSnapshot(s.name)} disabled={!!loadingAction}>
                              {loadingAction === `restore_${s.name}` ? <Loader2 className="size-3.5 animate-spin text-emerald-400 mr-1.5" /> : <RotateCcw className="size-3.5 text-emerald-400 mr-1.5" />}
                              <span>{loadingAction === `restore_${s.name}` ? 'Restoring...' : t('detail.restore')}</span>
                            </Button>
                            <Button size="sm" variant="destructive" onClick={() => promptDeleteSnapshot(s.name)} disabled={!!loadingAction}>
                              {loadingAction === `delete_${s.name}` ? <Loader2 className="size-3.5 animate-spin mr-1.5" /> : <Trash2 className="size-3.5 mr-1.5" />}
                              <span>{loadingAction === `delete_${s.name}` ? 'Deleting...' : t('common.delete')}</span>
                            </Button>
                          </div>
                        </div>
                      ))}
                    </div>
                  )}
                </div>
              </Card>
              <Card className="workspace-panel">
                <div className="flex items-center justify-between border-b border-border pb-3">
                  <div>
                    <h3 className="text-sm font-bold text-foreground flex items-center gap-2">
                      <RotateCcw className="size-4 text-primary" />
                      <span>{t('detail.snapSchedule')}</span>
                    </h3>
                    <p className="text-xs text-muted-foreground">{t('detail.snapScheduleDesc')}</p>
                  </div>
                  <Badge variant={snapConfig.enabled ? 'success' : 'outline'}>
                    {snapConfig.enabled ? t('detail.scheduleActive') : t('detail.scheduleDisabled')}
                  </Badge>
                </div>

                <form onSubmit={handleSaveSnapSchedule} className="grid grid-cols-1 sm:grid-cols-3 gap-4 text-xs font-sans items-end">
                  <div className="space-y-1">
                    <label className="block text-foreground font-medium">{t('detail.snapAuto')}</label>
                    <div className="flex items-center gap-2 pt-2">
                      <input
                        type="checkbox"
                        id="chk_snap_sched_enable"
                        checked={snapConfig.enabled}
                        onChange={e => setSnapConfig({ ...snapConfig, enabled: e.target.checked })}
                        className="accent-primary size-4"
                      />
                      <label htmlFor="chk_snap_sched_enable" className="text-xs text-foreground cursor-pointer font-bold">
                        {t('detail.enableSchedule')}
                      </label>
                    </div>
                  </div>

                  <div className="space-y-1">
                    <label className="block text-foreground font-medium">{t('detail.snapFreq')}</label>
                    <Select
                      value={snapConfig.schedule_cron}
                      onChange={e => setSnapConfig({ ...snapConfig, schedule_cron: e.target.value })}
                      disabled={!snapConfig.enabled}
                    >
                      <option value="0 * * * *">⏱️ {t('detail.hourly')}</option>
                      <option value="0 0 * * *">🌙 {t('detail.daily')}</option>
                      <option value="0 0 * * 0">📅 {t('detail.weekly')}</option>
                      <option value="0 0 1 * *">🗓️ {t('detail.monthly')}</option>
                    </Select>
                  </div>

                  <div className="space-y-1">
                    <label className="block text-foreground font-medium">{t('detail.snapRetention')}</label>
                    <Select
                      value={snapConfig.retention_days}
                      onChange={e => setSnapConfig({ ...snapConfig, retention_days: parseInt(e.target.value) || 7 })}
                      disabled={!snapConfig.enabled}
                    >
                      <option value={3}>{t('detail.retention3')}</option>
                      <option value={7}>{t('detail.retention7')}</option>
                      <option value={14}>{t('detail.retention14')}</option>
                      <option value={30}>{t('detail.retention30')}</option>
                    </Select>
                  </div>

                  <div className="sm:col-span-3 pt-2 flex justify-end">
                    <Button type="submit" disabled={loadingAction === 'save_snap_schedule'}>
                      {loadingAction === 'save_snap_schedule' ? <Loader2 className="size-3.5 animate-spin mr-1.5" /> : <Save className="size-3.5 mr-1.5" />}
                      <span>{loadingAction === 'save_snap_schedule' ? t('detail.saving') : t('detail.saveSchedule')}</span>
                    </Button>
                  </div>
                </form>
              </Card>
            </div>
          ))}
        </SectionTabPanel>

          {/* Tab 4: Terminal Shell Console (Persisted in DOM for continuous PTY session) */}
        <SectionTabPanel id={tabsId} section="terminal" active={activeTab === 'terminal'}>
          <div>
            <Card className="workspace-terminal overflow-hidden flex flex-col border-border">
              <header className="refine-terminal-header">
                <Terminal aria-hidden="true" />
                <div><h2>{t('detail.tabTerminal')}</h2><p>{lxdName} · {targetNode?.name || nodeId}</p></div>
              </header>
              {terminalOpened && <EmbeddedTerminal key={`${nodeId}/${lxdName}`} name={lxdName} nodeId={nodeId} />}
            </Card>
          </div>
        </SectionTabPanel>

        <SectionTabPanel id={tabsId} section="details" active={activeTab === 'details'}>
          {activeTab === 'details' && <div className="workspace-layout">
              {/* Creation Specs & OS Environment Metadata Card */}
              <Card className="p-5 space-y-4">
                <div className="border-b border-border pb-3">
                  <h3 className="text-sm font-bold text-foreground flex items-center gap-2">
                    <span>📦 {t('detail.specsTitle')}</span>
                  </h3>
                  <p className="text-xs text-muted-foreground mt-0.5">
                    {t('detail.specsDesc')}
                  </p>
                </div>

                <div className="instance-specs text-xs font-mono">
                  <div className="p-3 bg-secondary/30 rounded-lg border border-border space-y-1">
                    <span className="text-[11px] text-muted-foreground uppercase">{t('detail.baseImage')}</span>
                    <p className="text-foreground font-bold">
                      {lxdItem.os_image || '—'}
                    </p>
                  </div>

                  <div className="p-3 bg-secondary/30 rounded-lg border border-border space-y-1">
                    <span className="text-[11px] text-muted-foreground uppercase">{t('detail.architecture')}</span>
                    <p className="text-foreground font-bold">{lxdItem.os_architecture || '—'}</p>
                  </div>

                  <div className="p-3 bg-secondary/30 rounded-lg border border-border space-y-1">
                    <span className="text-[11px] text-muted-foreground uppercase">{t('detail.diskQuota')}</span>
                    <p className="text-foreground font-bold">{lxdItem.disk_gb ? `${lxdItem.disk_gb} GB` : '—'}</p>
                  </div>

                  <div className="p-3 bg-secondary/30 rounded-lg border border-border space-y-1">
                    <span className="text-[11px] text-muted-foreground uppercase">{t('detail.storagePool')}</span>
                    <p className="text-foreground font-bold">{lxdItem.storage_pool || '—'}</p>
                  </div>

                  <div className="p-3 bg-secondary/30 rounded-lg border border-border space-y-1">
                    <span className="text-[11px] text-muted-foreground uppercase">{t('detail.networkBridge')}</span>
                    <p className="text-foreground font-bold">{lxdItem.network || '—'}</p>
                  </div>

                  <div className="p-3 bg-secondary/30 rounded-lg border border-border space-y-1">
                    <span className="text-[11px] text-muted-foreground uppercase">{t('detail.preset')}</span>
                    <p className="text-primary font-bold capitalize">{lxdItem.template_preset || '—'}</p>
                  </div>

                  <div className="p-3 bg-secondary/30 rounded-lg border border-border space-y-1">
                    <span className="text-[11px] text-muted-foreground uppercase">{t('detail.timezone')}</span>
                    <p className="text-foreground font-bold">{lxdItem.timezone || '—'}</p>
                  </div>

                  <div className="p-3 bg-secondary/30 rounded-lg border border-border space-y-1">
                    <span className="text-[11px] text-muted-foreground uppercase">{t('detail.nesting')}</span>
                    <p className="text-emerald-400 font-bold">{lxdItem.nesting === true ? 'Enabled' : 'Disabled'}</p>
                  </div>

                  <div className="p-3 bg-secondary/30 rounded-lg border border-border space-y-1">
                    <span className="text-[11px] text-muted-foreground uppercase">{t('detail.createdAt')}</span>
                    <p className="text-foreground font-bold">
                      {lxdItem.created_at ? new Date(lxdItem.created_at).toLocaleString() : '—'}
                    </p>
                  </div>
                </div>
              </Card>

          <FactPanel title={t('console.instanceFacts')} facts={[
            [t('console.host'), targetNode?.name || nodeId],
            [t('detail.ipv4'), lxdItem.ipv4 || '—'],
            [t('detail.ramLimit'), lxdItem.ram_limit_mb ? `${lxdItem.ram_limit_mb} MB` : '—'],
            [t('detail.cpuAllocation'), lxdItem.cpu_cores || '—'],
            [t('detail.autostart'), configForm.autostart ? t('common.enabled') : t('common.disabled')],
          ]} />
        </div>}
        </SectionTabPanel>

      </section>

      {/* Confirmation Modal */}
      <ConfirmDialog
        isOpen={confirmModal.isOpen}
        title={confirmModal.title}
        message={confirmModal.message}
        requireMatchText={confirmModal.requireMatchText}
        loading={!!loadingAction}
        onConfirm={confirmModal.onConfirm}
        returnFocus={confirmModal.returnFocus}
        onClose={() => setConfirmModal({ isOpen: false, title: '', message: '', onConfirm: null })}
      />
    </div>
  );
}

export default LXDDetailPage;
