import { useQuery } from '@tanstack/react-query';
import { nodeActionQuery } from '../utils/queries';
import { DataError, PageSkeleton, FormSkeleton, SkeletonRows } from '../components/ui/loading';
import React, { useState } from 'react';
import { useOutletContext } from '../utils/outletContext';
import { Link, useParams, useNavigate } from '@tanstack/react-router';
import { EntityBackLink, EntityMenu, FactPanel } from '../components/ui/workspace';
import { Card, Button, Badge, Input } from '../components/ui/primitives';
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuRadioGroup, DropdownMenuRadioItem, DropdownMenuSeparator, DropdownMenuTrigger } from '../components/ui/dropdown-menu';
import { TerminalModal } from '../components/modals/TerminalModal';
import { NodeHostTerminal } from '../components/terminal/NodeHostTerminal';
import { ConfirmDialog } from '../components/modals/ConfirmDialog';
import { Plus, Layers, Ellipsis, Terminal, Square, Play, Trash2, Loader2, Server, Edit2, Check, X, Cpu, MemoryStick, HardDrive, Network, Gauge, Activity, RefreshCw, Zap } from 'lucide-react';
import { useI18n } from '../i18n';

export function NodeLXDsPage() {
  const { nodeId } = useParams({ strict: false });
  const navigate = useNavigate();
  const { nodes, clusterPending, clusterError, retryCluster, addToast, onOpenCreateLXD } = useOutletContext();
  const { t } = useI18n();

  const [activeTab, setActiveTab] = useState('containers');
  const [terminalOpened, setTerminalOpened] = useState(false);
  const selectSection = (section) => {
    if (section === 'terminal') setTerminalOpened(true);
    setActiveTab(section);
  };
  const [searchTerm, setSearchTerm] = useState('');
  const [activeTerminalTarget, setActiveTerminalTarget] = useState(null);
  const [loadingAction, setLoadingAction] = useState('');
  const [confirmModal, setConfirmModal] = useState({ isOpen: false, title: '', message: '', onConfirm: null });

  // Node Rename State
  const [isEditingName, setIsEditingName] = useState(false);
  const [nodeNewName, setNodeNewName] = useState('');
  const [renamingLoading, setRenamingLoading] = useState(false);

  const targetNode = nodes.find(n => n.id === nodeId) || null; // no fallback to wrong node
  const nodeLXDs = targetNode?.instances || [];

  const handleRenameNode = async () => {
    const trimmed = nodeNewName.trim();
    if (!trimmed) {
      addToast('error', t('nodes.nameRequired'));
      return;
    }
    setRenamingLoading(true);
    try {
      const res = await fetch(`/api/nodes/${nodeId}/action`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ action: 'rename_node', new_name: trimmed })
      });
      if (res.ok) {
        addToast('success', t('nodes.renameSuccess', { name: trimmed }));
        setIsEditingName(false);
      } else {
        addToast('error', await res.text());
      }
    } catch (e) {
      addToast('error', "Error: " + e.message);
    } finally {
      setRenamingLoading(false);
    }
  };

  const filteredLXDs = nodeLXDs.filter(item => {
    return item.name.toLowerCase().includes(searchTerm.toLowerCase()) ||
           (item.ipv4 && item.ipv4.includes(searchTerm));
  });

  const handleLXDAction = async (action, lxdName) => {
    setLoadingAction(`${action}_${lxdName}`);
    try {
      const res = await fetch(`/api/nodes/${nodeId}/action`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ action, name: lxdName })
      });
      if (res.ok) {
        addToast('success', t('node.actionDone', { name: lxdName, action }));
      } else {
        addToast('error', await res.text());
      }
    } catch (e) {
      addToast('error', "Error: " + e.message);
    } finally {
      setLoadingAction('');
      setConfirmModal({ isOpen: false, title: '', message: '', onConfirm: null });
    }
  };

  const promptDeleteLXD = (lxdName) => {
    setConfirmModal({
      isOpen: true,
      title: `${t('node.deleteLxdTitle')} '${lxdName}'`,
      message: t('node.deleteLxdMsg', { name: lxdName }),
      requireMatchText: lxdName,
      onConfirm: () => handleLXDAction('delete', lxdName)
    });
  };

  const handleDeleteNode = async () => {
    setLoadingAction('delete_node');
    try {
      const res = await fetch(`/api/nodes/${nodeId}/action`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ action: 'delete_node', confirm: nodeId })
      });
      if (res.ok) {
        addToast('success', t('node.deleteNodeSuccess', { name: targetNode?.name || nodeId }));
        navigate({ to: '/nodes' });
      } else {
        addToast('error', await res.text());
      }
    } catch (e) {
      addToast('error', "Error: " + e.message);
    } finally {
      setLoadingAction('');
      setConfirmModal({ isOpen: false, title: '', message: '', onConfirm: null });
    }
  };

  const promptDeleteNode = () => {
    const nameMatch = targetNode?.name || nodeId;
    setConfirmModal({
      isOpen: true,
      title: `⚠️ ${t('node.deleteNodeTitle')} '${nameMatch}'`,
      message: t('node.deleteNodeMsg', { name: nameMatch }),
      requireMatchText: nameMatch,
      onConfirm: handleDeleteNode
    });
  };

  // Custom Domain / IP State
  const [isEditingDomain, setIsEditingDomain] = useState(false);
  const [customDomainInput, setCustomDomainInput] = useState('');
  const [domainLoading, setDomainLoading] = useState(false);

  // Hardware & Benchmark State
  const hardwareQuery = useQuery({
    ...nodeActionQuery(nodeId, 'get_hardware'),
    enabled: activeTab === 'hardware' && Boolean(targetNode),
    staleTime: 120_000,
  });
  const hardware = hardwareQuery.data;
  const loadingHardware = hardwareQuery.isFetching;
  const [benchmark, setBenchmark] = useState(null);
  const [loadingBenchmark, setLoadingBenchmark] = useState(false);

  const postAction = async (action) => {
    const res = await fetch(`/api/nodes/${nodeId}/action`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ action })
    });
    if (!res.ok) throw new Error(await res.text());
    return res.json();
  };

  const runBenchmark = async () => {
    setLoadingBenchmark(true);
    setBenchmark(null);
    try {
      setBenchmark(await postAction('benchmark'));
    } catch (e) {
      addToast('error', `${t('bench.benchError')}: ${e.message}`);
    } finally {
      setLoadingBenchmark(false);
    }
  };

  const fmt = (n, digits = 1) => {
    if (n == null || isNaN(n)) return '—';
    return Number(n).toFixed(digits);
  };

  const Metric = ({ label, value, unit, color = 'text-foreground' }) => (
    <div className="p-4 rounded-xl bg-background border border-border space-y-1">
      <p className="text-[10px] font-mono text-muted-foreground uppercase tracking-wide truncate">{label}</p>
      <p className={`text-lg font-bold font-mono leading-tight ${color} break-all`}>
        {value} {unit && <span className="text-[11px] text-muted-foreground font-normal">{unit}</span>}
      </p>
    </div>
  );

  const handleUpdateDomain = async () => {
    setDomainLoading(true);
    try {
      const res = await fetch(`/api/nodes/${nodeId}/action`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ action: 'update_node_domain', custom_ip_domain: customDomainInput.trim() })
      });
      if (res.ok) {
        addToast('success', t('node.customDomainUpdated'));
        setIsEditingDomain(false);
      } else {
        addToast('error', await res.text());
      }
    } catch (e) {
      addToast('error', "Error: " + e.message);
    } finally {
      setDomainLoading(false);
    }
  };

  if (clusterPending) return <PageSkeleton kind="node" />;
  if (clusterError) return <DataError retry={retryCluster} />;
  if (!targetNode) return <Card className="workspace-panel">{t('console.nodeNotFound', { name: nodeId })}</Card>;

  return (
    <div className="console-page">
      <EntityBackLink to="/nodes">{t('console.backToNodes')}</EntityBackLink>
      <div className="refine-entity-header">
        <div className="entity-heading">
          <div className="entity-title-row">
            {isEditingName ? (
              <div className="entity-rename">
                <Input
                  type="text"
                  value={nodeNewName}
                  onChange={(e) => setNodeNewName(e.target.value)}
                  placeholder={t('node.renamePlaceholder')}
                  className="h-8 min-w-0 max-w-56 text-sm font-bold"
                  autoFocus
                />
                <Button size="sm" onClick={handleRenameNode} disabled={renamingLoading} className="h-8 px-2.5">
                  {renamingLoading ? <Loader2 className="size-3.5 animate-spin" /> : <Check className="size-3.5" />}
                </Button>
                <Button variant="ghost" size="sm" onClick={() => setIsEditingName(false)} disabled={renamingLoading} className="h-8 px-2.5">
                  <X className="size-3.5" />
                </Button>
              </div>
            ) : (
              <div className="entity-rename">
                <h1 className="console-page-title entity-title">
                  <span className={`size-2.5 shrink-0 rounded-full ${targetNode?.status === 'online' ? 'bg-emerald-400 animate-pulse' : 'bg-muted-foreground'}`}></span>
                  <span>{targetNode?.name || nodeId}</span>
                </h1>
                <EntityMenu label={t('console.nodeActions', { name: targetNode.name })}>
                  <DropdownMenuRadioGroup value={activeTab} onValueChange={selectSection}>
                    {[
                      ['containers', t('node.lxdContainers', { n: nodeLXDs.length }), Layers],
                      ['details', t('console.nodeFacts'), Server],
                      ['hardware', t('node.hardwareTab'), Cpu],
                      ['network', t('console.networkSection'), Network],
                      ['terminal', t('node.hostTerminal'), Terminal],
                    ].map(([key, label, Icon]) => (
                      <DropdownMenuRadioItem key={key} value={key}><Icon aria-hidden="true" />{label}</DropdownMenuRadioItem>
                    ))}
                  </DropdownMenuRadioGroup>
                  <DropdownMenuSeparator />
                  <DropdownMenuItem onSelect={() => { setNodeNewName(targetNode.name); setIsEditingName(true); }}>
                    <Edit2 aria-hidden="true" />{t('nodes.renameNode')}
                  </DropdownMenuItem>
                  {!targetNode.is_master && <DropdownMenuItem data-destructive onSelect={promptDeleteNode}>
                    <Trash2 aria-hidden="true" />{t('node.deleteNode')}
                  </DropdownMenuItem>}
                </EntityMenu>
              </div>
            )}
          </div>
        </div>
      </div>

      <section className="workspace-content">
          {activeTab === 'network' && (
            <Card className="workspace-panel">
              <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
                <div>
                  <h3 className="text-xs font-bold text-foreground flex items-center gap-2">
                    <span>{t('node.customDomainTitle')}</span>
                    {targetNode?.custom_ip_domain && <Badge variant="success" className="text-[10px] py-0">{t('node.customDomainActive')}</Badge>}
                  </h3>
                  <p className="text-[11px] text-muted-foreground">
                    {t('node.customDomainDesc')}
                  </p>
                </div>

                <div className="flex items-center gap-2">
                  <Input
                    type="text"
                    aria-label={t('node.customDomainTitle')}
                    placeholder={t('node.customDomainPlaceholder')}
                    value={customDomainInput}
                    onChange={(e) => setCustomDomainInput(e.target.value)}
                    className="h-8 text-xs font-mono w-full sm:w-64"
                  />
                  <Button size="sm" className="h-8 text-xs" onClick={handleUpdateDomain} disabled={domainLoading}>
                    {domainLoading ? <Loader2 className="size-3.5 animate-spin" /> : <Check className="size-3.5 mr-1" />}
                    <span>{t('common.save')}</span>
                  </Button>
                </div>
              </div>
            </Card>

          )}
          {/* Tab: LXD Containers */}
          <div className={activeTab === 'containers' ? 'workspace-stack' : 'hidden'}>
            <Card className="overflow-hidden">
              <header className="entity-table-toolbar">
                <div className="flex flex-wrap items-center justify-between gap-3">
                  <h2 className="flex items-center gap-2 text-sm font-bold">
                    <Layers className="size-4 text-primary" aria-hidden="true" />
                    {t('node.lxdContainers', { n: filteredLXDs.length })}
                  </h2>
                  <Button className="min-h-11" onClick={() => onOpenCreateLXD(nodeId)} disabled={targetNode.status === 'offline'}>
                    <Plus className="size-4" aria-hidden="true" />{t('node.createLxd')}
                  </Button>
                </div>
                <Input
                  type="search"
                  aria-label={t('node.search')}
                  placeholder={t('node.search')}
                  value={searchTerm}
                  onChange={(e) => setSearchTerm(e.target.value)}
                  className="w-full sm:max-w-72"
                />
              </header>
              {!Array.isArray(targetNode.instances) || targetNode.status === 'offline' ? <DataError retry={retryCluster} /> :
              <div className="console-table-scroll">
                <table className="console-table workspace-workloads">
                  <thead>
                    <tr className="border-b border-border text-[11px] font-mono text-muted-foreground uppercase tracking-wider bg-background">
                      <th className="py-3.5 px-4">{t('node.containerName')}</th>
                      <th className="py-3.5 px-4">Status</th>
                      <th className="workspace-workload-extra">{t('node.ipv4')}</th>
                      <th className="workspace-workload-extra">{t('node.ramAllocation')}</th>
                      <th className="workspace-workload-menu">{t('console.actions')}</th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-border text-xs font-sans">
                    {filteredLXDs.length === 0 ? (
                      <tr>
                        <td colSpan="5" className="text-center py-12 text-muted-foreground font-mono">
                          {t('node.noContainers')}
                        </td>
                      </tr>
                    ) : (
                      filteredLXDs.map((item, idx) => {
                        const isRunning = item.status.toLowerCase() === 'running';
                        const isItemLoading = loadingAction.endsWith(`_${item.name}`);

                        return (
                          <tr key={`${nodeId}-${item.name}-${idx}`} className="hover:bg-accent/50 transition">
                            <td className="workspace-workload-name font-bold text-foreground">
                              <span className={`size-2 rounded-full ${isRunning ? 'bg-emerald-400' : 'bg-muted-foreground'}`}></span>
                              <Link to="/lxds/$nodeId/$lxdName" params={{ nodeId, lxdName: item.name }} className="hover:underline text-primary">{item.name}</Link>
                              <small className="workspace-workload-ip">{item.ipv4 || '—'}</small>
                            </td>
                            <td className="py-3.5 px-4 font-mono">
                              <span className={isRunning ? 'text-emerald-400 font-bold' : 'text-muted-foreground'}>
                                {isRunning ? t('common.running') : item.status}
                              </span>
                            </td>
                            <td className="workspace-workload-extra font-mono text-foreground">{item.ipv4 || '—'}</td>
                            <td className="workspace-workload-extra font-mono text-foreground">{item.ram_used_mb ? `${item.ram_used_mb} MB` : '—'}</td>
                            <td className="workspace-workload-menu">
                              <DropdownMenu>
                                <DropdownMenuTrigger asChild>
                                  <Button variant="ghost" size="icon" className="entity-edit" aria-label={t('console.instanceActions', { name: item.name })}>
                                    <Ellipsis aria-hidden="true" />
                                  </Button>
                                </DropdownMenuTrigger>
                                <DropdownMenuContent align="end">
                                  {isRunning && (
                                    <DropdownMenuItem onSelect={() => setActiveTerminalTarget(item)}>
                                      <Terminal aria-hidden="true" />{t('node.terminalShell')}
                                    </DropdownMenuItem>
                                  )}
                                  <DropdownMenuItem disabled={isItemLoading} onSelect={() => handleLXDAction(isRunning ? 'stop' : 'start', item.name)}>
                                    {isRunning ? <Square aria-hidden="true" /> : <Play aria-hidden="true" />}
                                    {t(isRunning ? 'common.stop' : 'common.start')}
                                  </DropdownMenuItem>
                                  <DropdownMenuSeparator />
                                  <DropdownMenuItem data-destructive disabled={isItemLoading} onSelect={() => promptDeleteLXD(item.name)}>
                                    <Trash2 aria-hidden="true" />{t('common.delete')}
                                  </DropdownMenuItem>
                                </DropdownMenuContent>
                              </DropdownMenu>
                            </td>
                          </tr>
                        );
                      })
                    )}
                  </tbody>
                </table>
              </div>}
            </Card>
          </div>

          {/* Tab: Host Terminal */}
          <div className={activeTab === 'terminal' ? 'block' : 'hidden'}>
            <Card className="workspace-terminal overflow-hidden flex flex-col border-border">
              <header className="refine-terminal-header">
                <Terminal aria-hidden="true" />
                <div><h2>{t('node.hostTerminal')}</h2><p>{targetNode?.name || nodeId} · {targetNode?.ip || '—'}</p></div>
              </header>
              {terminalOpened && <NodeHostTerminal key={nodeId} nodeId={nodeId} />}
            </Card>
          </div>

          {/* Tab: Hardware & Benchmark */}
          <div className={activeTab === 'hardware' ? 'workspace-stack' : 'hidden'}>
            {/* Actions */}
            <Card className="p-4 flex flex-col sm:flex-row sm:items-center justify-between gap-3">
              <div>
                <h2 className="text-sm font-bold text-foreground flex items-center gap-2">
                  <Cpu className="size-4 text-primary" />
                  <span>{t('bench.hardwareTitle')}</span>
                </h2>
                <p className="text-xs text-muted-foreground">{t('bench.benchDesc')}</p>
              </div>
              <div className="flex items-center gap-2">
                <Button variant="outline" size="sm" onClick={() => hardwareQuery.refetch()} disabled={loadingHardware || loadingBenchmark}>
                  <RefreshCw className={`size-3.5 mr-1.5 ${loadingHardware ? 'animate-spin' : ''}`} />
                  {t('bench.refresh')}
                </Button>
                <Button size="sm" onClick={runBenchmark} disabled={loadingBenchmark || loadingHardware}>
                  {loadingBenchmark ? <Loader2 className="size-3.5 mr-1.5 animate-spin" /> : <Zap className="size-3.5 mr-1.5" />}
                  {t('bench.run')}
                </Button>
              </div>
            </Card>

            {hardwareQuery.isPending ? (
              <Card className="workspace-panel"><FormSkeleton fields={4} /></Card>
            ) : hardware ? (
              <>
                {/* System overview */}
                <Card className="p-5 space-y-3">
                  <h3 className="text-xs font-bold text-muted-foreground uppercase tracking-wider font-mono flex items-center gap-2">
                    <Activity className="size-3.5" /> {t('bench.overview')}
                  </h3>
                  <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-3">
                    <Metric label={t('bench.hostname')} value={hardware.hostname || '—'} />
                    <Metric label={t('bench.os')} value={hardware.os || '—'} />
                    <Metric label={t('bench.kernel')} value={hardware.kernel || '—'} />
                    <Metric label={t('bench.arch')} value={hardware.architecture || '—'} />
                    <Metric label={t('bench.uptime')} value={hardware.uptime || '—'} />
                    <Metric label={t('bench.ramTotal')} value={hardware.ram_total_mb ? `${(hardware.ram_total_mb / 1024).toFixed(1)} GB` : '—'} />
                  </div>
                </Card>

                {/* CPU */}
                <Card className="p-5 space-y-3">
                  <h3 className="text-xs font-bold text-muted-foreground uppercase tracking-wider font-mono flex items-center gap-2">
                    <Cpu className="size-3.5" /> {t('bench.cpuTitle')}
                  </h3>
                  <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-5 gap-3">
                    <div className="sm:col-span-2"><Metric label={t('bench.model')} value={hardware.cpu?.model || '—'} /></div>
                    <Metric label={t('bench.sockets')} value={hardware.cpu?.sockets ?? '—'} />
                    <Metric label={t('bench.cores')} value={hardware.cpu?.cores ?? '—'} />
                    <Metric label={t('bench.threads')} value={hardware.cpu?.threads ?? '—'} />
                  </div>
                  {hardware.cpu?.frequency && (
                    <p className="text-[11px] font-mono text-muted-foreground">{t('bench.frequency')}: {hardware.cpu.frequency}</p>
                  )}
                </Card>

                {/* Disks */}
                <Card className="p-5 space-y-3">
                  <h3 className="text-xs font-bold text-muted-foreground uppercase tracking-wider font-mono flex items-center gap-2">
                    <HardDrive className="size-3.5" /> {t('bench.disksTitle')}
                  </h3>
                  {hardware.disks?.length ? (
                    <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-3">
                      {hardware.disks.map(d => (
                        <div key={d.name} className="p-4 rounded-xl bg-background border border-border">
                          <p className="font-bold text-foreground font-mono text-xs flex items-center gap-2">
                            <HardDrive className="size-3.5 text-cyan-400" /> {d.name}
                          </p>
                          <p className="text-[11px] text-muted-foreground truncate mt-1" title={d.model}>{d.model || '—'}</p>
                          <div className="flex items-center justify-between mt-2">
                            <Badge variant={d.type === 'ssd' ? 'success' : d.type === 'hdd' ? 'warning' : 'outline'}>
                              {d.type === 'ssd' ? t('bench.typeSSD') : d.type === 'hdd' ? t('bench.typeHDD') : t('bench.typeUnknown')}
                            </Badge>
                            <span className="text-xs font-mono text-foreground">{d.size_gb} GB</span>
                          </div>
                        </div>
                      ))}
                    </div>
                  ) : (
                    <p className="text-xs font-mono text-muted-foreground">—</p>
                  )}
                </Card>

                {/* Network interfaces */}
                <Card className="p-5 space-y-3">
                  <h3 className="text-xs font-bold text-muted-foreground uppercase tracking-wider font-mono flex items-center gap-2">
                    <Network className="size-3.5" /> {t('bench.netTitle')}
                  </h3>
                  {hardware.networks?.length ? (
                    <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                      {hardware.networks.map(n => (
                        <div key={n.name} className="p-4 rounded-xl bg-background border border-border space-y-1.5">
                          <div className="flex items-center justify-between">
                            <p className="font-bold text-foreground font-mono text-xs flex items-center gap-2">
                              <Network className="size-3.5 text-emerald-400" /> {n.name}
                            </p>
                            <Badge variant={n.state === 'up' ? 'success' : 'secondary'}>
                              {n.state === 'up' ? t('bench.ifStateUp') : t('bench.ifStateDown')}
                            </Badge>
                          </div>
                          <p className="text-[10px] font-mono text-muted-foreground">{t('bench.ifMac')}: {n.mac || '—'}</p>
                          {n.speed && <p className="text-[10px] font-mono text-muted-foreground">{t('bench.ifSpeed')}: {n.speed} Mb/s</p>}
                          {n.addresses?.length > 0 && (
                            <div className="flex flex-wrap gap-1">
                              {n.addresses.map(a => (
                                <span key={a} className="px-1.5 py-0.5 rounded bg-primary/10 text-primary font-mono text-[10px]">{a}</span>
                              ))}
                            </div>
                          )}
                        </div>
                      ))}
                    </div>
                  ) : (
                    <p className="text-xs font-mono text-muted-foreground">—</p>
                  )}
                </Card>
              </>
            ) : <DataError retry={hardwareQuery.refetch} />}

            {/* Benchmark */}
            <Card className="p-5 space-y-4">
              <div className="flex items-center justify-between">
                <h3 className="text-xs font-bold text-muted-foreground uppercase tracking-wider font-mono flex items-center gap-2">
                  <Gauge className="size-3.5" /> {t('bench.benchTitle')}
                </h3>
                {loadingBenchmark && (
                  <span className="text-xs font-mono text-muted-foreground flex items-center gap-2">
                    <Loader2 className="size-3.5 animate-spin text-primary" /> {t('bench.running')}
                  </span>
                )}
              </div>

              {loadingBenchmark ? <SkeletonRows count={2} /> : benchmark ? (
                <div className="space-y-5">
                  {/* Speed Index */}
                  <div className="p-5 rounded-2xl bg-gradient-to-br from-primary/15 via-background to-emerald-500/10 border border-primary/20">
                    <div className="flex items-center justify-between">
                      <div>
                        <p className="text-xs font-bold text-foreground uppercase tracking-wider font-mono flex items-center gap-2">
                          <Zap className="size-4 text-amber-400" /> {t('bench.speedIndex')}
                        </p>
                        <p className="text-[11px] text-muted-foreground mt-1">{t('bench.indexDesc')}</p>
                      </div>
                      <div className="text-right">
                        <span className={`text-5xl font-extrabold font-mono ${benchmark.speed_index >= 70 ? 'text-emerald-400' : benchmark.speed_index >= 40 ? 'text-amber-400' : 'text-red-400'}`}>
                          {benchmark.speed_index}
                        </span>
                        <span className="text-sm font-mono text-muted-foreground">/100</span>
                      </div>
                    </div>
                    <div className="mt-3 h-2.5 rounded-full bg-background border border-border overflow-hidden">
                      <div
                        className={`h-full rounded-full transition-all duration-700 ${benchmark.speed_index >= 70 ? 'bg-emerald-400' : benchmark.speed_index >= 40 ? 'bg-amber-400' : 'bg-red-400'}`}
                        style={{ width: `${Math.min(100, Math.max(0, benchmark.speed_index))}%` }}
                      />
                    </div>
                  </div>

                  {/* Metric grid */}
                  <div className="grid grid-cols-2 md:grid-cols-3 lg:grid-cols-4 gap-3">
                    <Metric label={t('bench.cpuSingle')} value={fmt(benchmark.cpu_score, 0)} unit={t('bench.opsPerSec')} color="text-sky-400" />
                    <Metric label={t('bench.cpuMulti')} value={fmt(benchmark.cpu_multi_score, 0)} unit={t('bench.opsPerSec')} color="text-sky-400" />
                    <Metric label={t('bench.memWrite')} value={fmt(benchmark.memory_write_mbs)} unit={t('bench.mbs')} color="text-purple-400" />
                    <Metric label={t('bench.memRead')} value={fmt(benchmark.memory_read_mbs)} unit={t('bench.mbs')} color="text-purple-400" />
                    <Metric label={t('bench.diskWrite')} value={fmt(benchmark.disk_write_mbs)} unit={t('bench.mbs')} color="text-cyan-400" />
                    <Metric label={t('bench.diskRead')} value={fmt(benchmark.disk_read_mbs)} unit={t('bench.mbs')} color="text-cyan-400" />
                    <Metric
                      label={t('bench.net')}
                      value={benchmark.network_ok ? fmt(benchmark.network_mbps) : '—'}
                      unit={benchmark.network_ok ? t('bench.mbps') : t('bench.netUnreachable')}
                      color="text-emerald-400"
                    />
                    <Metric label={t('bench.duration')} value={benchmark.duration_sec != null ? `${benchmark.duration_sec.toFixed(1)} s` : '—'} />
                  </div>
                </div>
              ) : (
                <div className="p-8 text-center text-xs font-mono text-muted-foreground border border-dashed border-border rounded-xl">
                  {t('bench.benchDesc')}
                </div>
              )}
            </Card>
          </div>

        {activeTab === 'details' && (
          <FactPanel title={t('console.nodeFacts')} facts={[
            [t('console.status'), targetNode?.status === 'online' ? t('common.online') : t('common.offline')],
            [t('node.internalIp'), targetNode?.ip || '—'],
            [t('node.uptime'), targetNode?.uptime || '—'],
            [t('node.ramUsage'), targetNode?.ram_total_mb ? `${targetNode.ram_used_mb || 0} / ${targetNode.ram_total_mb} MB` : '—'],
            [t('console.inventory'), nodeLXDs.length],
          ]} />
        )}
      </section>

      {/* LXD Container Terminal Modal */}
      {activeTerminalTarget && (
        <TerminalModal target={{ ...activeTerminalTarget, nodeId, node_name: targetNode?.name || nodeId }} onClose={() => setActiveTerminalTarget(null)} />
      )}

      <ConfirmDialog
        isOpen={confirmModal.isOpen}
        title={confirmModal.title}
        message={confirmModal.message}
        requireMatchText={confirmModal.requireMatchText}
        loading={!!loadingAction}
        onConfirm={confirmModal.onConfirm}
        onClose={() => setConfirmModal({ isOpen: false, title: '', message: '', onConfirm: null })}
      />
    </div>
  );
}

export default NodeLXDsPage;
