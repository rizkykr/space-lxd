import { DataError, PageSkeleton } from '../components/ui/loading';
import React, { useState, useEffect, useRef } from 'react';
import { useOutletContext } from '../utils/outletContext';
import { Link } from '@tanstack/react-router';
import { Disclosure, EntityMenu } from '../components/ui/workspace';
import { DropdownMenuItem } from '../components/ui/dropdown-menu';
import { Card, Button, Select } from '../components/ui/primitives';
import { SVGSparklineChart } from '../utils/SVGSparklineChart';
import { TerminalModal } from '../components/modals/TerminalModal';
import { LineChart, ChevronDown, ChevronUp, Terminal, Play, Square } from 'lucide-react';
import { useI18n } from '../i18n';

export function MonitoringPage() {
  const { nodes, clusterPending, clusterError, retryCluster, clusterSampleAt, addToast } = useOutletContext();
  const { t } = useI18n();

  const [selectedNodeId, setSelectedNodeId] = useState('all');
  const [expandedNodes, setExpandedNodes] = useState({});
  const [activeTerminalTarget, setActiveTerminalTarget] = useState(null);
  const terminalOpener = useRef(null);

  const [cpuHistory, setCpuHistory] = useState({});
  const [ramHistory, setRamHistory] = useState({});
  const [netHistory, setNetHistory] = useState({});
  const [netRate, setNetRate] = useState({});
  const prevNet = useRef({});

  // Drive charts from the realtime snapshot pushed by the master WebSocket (~2s).
  useEffect(() => {
    nodes.forEach(n => {
      const cpuVal = Math.max(0, Math.min(100, n.cpu_usage_pct || 0));
      const ramVal = n.ram_total_mb > 0 ? Math.max(0, Math.min(100, (n.ram_used_mb / n.ram_total_mb) * 100)) : 0;

      setCpuHistory(prev => ({ ...prev, [n.id]: [...(prev[n.id] || []), cpuVal].slice(-20) }));
      setRamHistory(prev => ({ ...prev, [n.id]: [...(prev[n.id] || []), ramVal].slice(-20) }));

      // Network rate (KB/s) from cumulative counter deltas across ~2s ticks.
      const rx = n.net_rx_bytes || 0;
      const tx = n.net_tx_bytes || 0;
      const prevRx = prevNet.current[n.id]?.rx ?? rx;
      const prevTx = prevNet.current[n.id]?.tx ?? tx;
      const rate = (Math.max(0, rx - prevRx) + Math.max(0, tx - prevTx)) / 2048;
      prevNet.current[n.id] = { rx, tx };

      setNetRate(prev => ({ ...prev, [n.id]: rate }));
      setNetHistory(prev => ({ ...prev, [n.id]: [...(prev[n.id] || []), rate].slice(-20) }));
    });
  }, [nodes, clusterSampleAt]);

  const toggleExpandNode = (nodeId) => {
    setExpandedNodes(prev => ({ ...prev, [nodeId]: !prev[nodeId] }));
  };

  const activeNodes = selectedNodeId === 'all' ? nodes : nodes.filter(n => n.id === selectedNodeId);

  const handleLXDAction = async (nodeId, action, lxdName) => {
    try {
      const res = await fetch(`/api/nodes/${nodeId}/action`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ action, name: lxdName })
      });
      if (res.ok) {
        addToast('success', t('mon.actionDone', { action, name: lxdName }));
      } else {
        addToast('error', await res.text());
      }
    } catch (e) {
      addToast('error', e.message);
    }
  };

  if (clusterPending) return <PageSkeleton kind="monitoring" />;
  if (clusterError) return <DataError retry={retryCluster} />;

  return (
    <div className="console-page">
      <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-4">
        <div>
          <h1 className="console-page-title">
            {t('mon.title')}
          </h1>
          <p className="console-page-description">{t('mon.subtitle')}</p>
        </div>

        <Select
          aria-label={t('nav.nodes')}
          value={selectedNodeId}
          onChange={(e) => setSelectedNodeId(e.target.value)}
          className="w-full sm:w-64"
        >
          <option value="all">{t('mon.allNodes', { n: nodes.length })}</option>
          {nodes.map(n => <option key={n.id} value={n.id}>{t('mon.node', { name: n.name })}</option>)}
        </Select>
      </div>

      <div className="workspace-stack">
        {activeNodes.map(node => {
          const isExpanded = !!expandedNodes[node.id];
          const nodeLXDs = node.instances || [];

          return (
            <Card key={node.id} className="workspace-monitor refine-monitor">
              <div className="workspace-monitor-identity refine-monitor-header">
              <div className="refine-monitor-toolbar">
                <div>
                  <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
                    <span className={`size-2 shrink-0 rounded-full ${node.status === 'online' ? 'bg-emerald-500' : 'bg-muted-foreground'}`}></span>
                    <h2 className="min-w-0 text-lg font-bold text-foreground tracking-tight">{node.name}</h2>
                  </div>
                  <p className="text-xs font-mono text-muted-foreground mt-1">
                    {node.ip || '—'}{node.os_name ? ` · ${node.os_name}` : ''}
                  </p>
                </div>

                <Button variant="outline" size="sm" onClick={() => toggleExpandNode(node.id)}>
                  <span>{isExpanded ? t('mon.hideContainers') : t('mon.showContainers', { n: nodeLXDs.length })}</span>
                  {isExpanded ? <ChevronUp className="size-4 ml-1" /> : <ChevronDown className="size-4 ml-1" />}
                </Button>
              </div>

              </div>
              <div className="flex flex-wrap gap-x-4 gap-y-1 text-sm text-muted-foreground">
                <span>{t('mon.cpu')} <strong className="text-foreground">{(node.cpu_usage_pct || 0).toFixed(1)}%</strong></span>
                <span>{t('mon.ram')} <strong className="text-foreground">{((node.ram_used_mb || 0) / 1024).toFixed(1)} GB</strong></span>
                <span>{t('mon.network')} <strong className="text-foreground">{t('mon.kbs', { n: (netRate[node.id] || 0).toFixed(1) })}</strong></span>
              </div>
              <Disclosure label={t('mon.charts')}>
              <div className="workspace-monitor-charts">
                <div className="space-y-2">
                  <div className="flex justify-between text-xs font-mono">
                    <span className="text-foreground font-bold">{t('mon.cpu')}</span>
                    <span className="text-sky-400 font-bold">{(node.cpu_usage_pct || 0).toFixed(1)}%</span>
                  </div>
                  <SVGSparklineChart points={cpuHistory[node.id] || []} color="#38bdf8" max={100} height={120} />
                </div>

                <div className="space-y-2">
                  <div className="flex justify-between text-xs font-mono">
                    <span className="text-foreground font-bold">{t('mon.ram')}</span>
                    <span className="text-purple-400 font-bold">
                      {((node.ram_used_mb || 0) / 1024).toFixed(1)} / {((node.ram_total_mb || 0) / 1024).toFixed(1)} GB
                    </span>
                  </div>
                  <SVGSparklineChart points={ramHistory[node.id] || []} color="#a855f7" max={100} height={120} />
                </div>

                <div className="space-y-2">
                  <div className="flex justify-between text-xs font-mono">
                    <span className="text-foreground font-bold">{t('mon.network')}</span>
                    <span className="text-emerald-400 font-bold">{t('mon.kbs', { n: (netRate[node.id] || 0).toFixed(1) })}</span>
                  </div>
                  <SVGSparklineChart points={netHistory[node.id] || []} color="#10b981" max={500} height={120} />
                </div>
              </div>

              </Disclosure>

              {isExpanded && (
                <div className="workspace-monitor-expanded workspace-stack">
                  <h3 className="text-xs font-bold text-muted-foreground uppercase tracking-wider font-mono">
                    {t('mon.containerTelemetry')} ({nodeLXDs.length})
                  </h3>

                  <div className="overflow-x-auto border border-border rounded-lg">
                    <table className="console-table workspace-workloads">
                      <thead>
                        <tr className="bg-background border-b border-border text-muted-foreground uppercase text-[10px]">
                          <th className="py-2.5 px-3">{t('mon.container')}</th>
                          <th className="py-2.5 px-3">Status</th>
                          <th className="workspace-workload-extra">{t('mon.ip')}</th>
                          <th className="workspace-workload-extra">{t('mon.ramUsed')}</th>
                          <th className="workspace-workload-menu">{t('mon.action')}</th>
                        </tr>
                      </thead>
                      <tbody className="divide-y divide-border font-sans">
                        {nodeLXDs.length === 0 ? (
                          <tr><td colSpan="5" className="text-center py-6 text-muted-foreground">{t('mon.noContainers')}</td></tr>
                        ) : (
                          nodeLXDs.map((lxd, idx) => {
                            const isRunning = lxd.status.toLowerCase() === 'running';
                            return (
                              <tr key={idx} className="hover:bg-accent/40 transition">
                                <td className="workspace-workload-name font-bold text-foreground">
                                  <Link to="/lxds/$nodeId/$lxdName" params={{ nodeId: node.id, lxdName: lxd.name }} className="text-primary hover:underline">{lxd.name}</Link>
                                  <small className="workspace-workload-ip">{lxd.ipv4 || '—'}</small>
                                </td>
                                <td className="py-2.5 px-3 font-mono">
                                  <span className={isRunning ? 'text-emerald-400 font-bold' : 'text-muted-foreground'}>{lxd.status}</span>
                                </td>
                                <td className="workspace-workload-extra font-mono">{lxd.ipv4 || '—'}</td>
                                <td className="workspace-workload-extra font-mono">{lxd.ram_used_mb ? `${lxd.ram_used_mb} MB` : '—'}</td>
                                <td className="workspace-workload-menu">
                                  <EntityMenu onOpen={button => { terminalOpener.current = button; }} label={t('console.instanceActions', { name: lxd.name })}>
                                    {isRunning && <DropdownMenuItem onSelect={() => setActiveTerminalTarget({ ...lxd, node_id: node.id, node_name: node.name })}>
                                      <Terminal aria-hidden="true" />{t('mon.terminal')}
                                    </DropdownMenuItem>}
                                    <DropdownMenuItem onSelect={() => handleLXDAction(node.id, isRunning ? 'stop' : 'start', lxd.name)}>
                                      {isRunning ? <Square aria-hidden="true" /> : <Play aria-hidden="true" />}
                                      {t(isRunning ? 'mon.stop' : 'mon.start')}
                                    </DropdownMenuItem>
                                  </EntityMenu>
                                </td>
                              </tr>
                            );
                          })
                        )}
                      </tbody>
                    </table>
                  </div>
                </div>
              )}
            </Card>
          );
        })}
      </div>

      {activeTerminalTarget && (
        <TerminalModal returnFocus={terminalOpener} target={activeTerminalTarget} onClose={() => setActiveTerminalTarget(null)} />
      )}
    </div>
  );
}

export default MonitoringPage;
