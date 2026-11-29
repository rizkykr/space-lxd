import { DataError, PageSkeleton } from '../components/ui/loading';
import React, { useState } from 'react';
import { useOutletContext } from '../utils/outletContext';
import { Link } from '@tanstack/react-router';
import { Card, Button, Badge, Input } from '../components/ui/primitives';
import { Plus, ArrowRight, Server, LayoutGrid, List, Search, Edit2, Check, X, Loader2 } from 'lucide-react';
import { useI18n } from '../i18n';

export function NodesPage() {
  const { nodes, clusterPending, clusterError, retryCluster, addToast, onOpenAddNode } = useOutletContext();
  const { t } = useI18n();

  const [view, setView] = useState(() => localStorage.getItem('space-lxd-node-view') === 'grid' ? 'grid' : 'list');
  const [query, setQuery] = useState('');
  const searchTerm = query.trim().toLowerCase();
  const filteredNodes = nodes.filter(node => !searchTerm || [node.name, node.ip, node.custom_ip_domain].some(value => value?.toLowerCase().includes(searchTerm)));

  const [editingNodeId, setEditingNodeId] = useState(null);
  const [editingName, setEditingName] = useState('');
  const [loadingNodeId, setLoadingNodeId] = useState(null);

  const handleRenameNode = async (nodeId, e) => {
    e.stopPropagation();
    const trimmed = editingName.trim();
    if (!trimmed) {
      addToast('error', t('nodes.nameRequired'));
      return;
    }
    setLoadingNodeId(nodeId);
    try {
      const res = await fetch(`/api/nodes/${nodeId}/action`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ action: 'rename_node', new_name: trimmed })
      });
      if (res.ok) {
        addToast('success', t('nodes.renameSuccess', { name: trimmed }));
        setEditingNodeId(null);
      } else {
        addToast('error', await res.text());
      }
    } catch (err) {
      addToast('error', t('nodes.error', { msg: err.message }));
    } finally {
      setLoadingNodeId(null);
    }
  };

  if (clusterPending) return <PageSkeleton kind="nodes" view={view} />;
  if (clusterError) return <DataError retry={retryCluster} />;

  return (
    <div className="console-page">
      <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-4">
        <div>
          <h1 className="console-page-title">
            {t('nodes.title')}
          </h1>
          <p className="console-page-description">{t('nodes.subtitle')}</p>
        </div>
        <Button onClick={onOpenAddNode} className="w-full sm:w-auto">
          <Plus className="size-4 mr-1.5" />
          <span>{t('nodes.add')}</span>
        </Button>
      </div>

      <Card className="refine-toolbar node-toolbar">
        <div className="console-search"><Search aria-hidden="true" /><Input type="search" value={query}
          onChange={event => setQuery(event.target.value)} aria-label={t('console.searchNodes')} placeholder={t('console.searchNodes')} /></div>
        <div className="refine-toggle" role="group" aria-label={t('console.nodeView')}>
          {[['list', List], ['grid', LayoutGrid]].map(([mode, Icon]) => (
            <Button key={mode} type="button" variant="ghost" aria-pressed={view === mode} onClick={() => {
              setView(mode);
              localStorage.setItem('space-lxd-node-view', mode);
            }}><Icon data-icon="inline-start" aria-hidden="true" />{t(`console.view.${mode}`)}</Button>
          ))}
        </div>
      </Card>

      {filteredNodes.length === 0 && <Card className="workspace-panel">{t(searchTerm ? 'console.noNodesMatch' : 'console.noNodes')}</Card>}
      <div className="workspace-node-list" data-view={view}>
        {view === 'list' && filteredNodes.length > 0 && (
          <div className="node-list-columns" aria-hidden="true">
            {['console.host', 'console.address', 'console.status', 'console.nodeRole', 'console.nodeInstances'].map(label => <span key={label}>{t(label)}</span>)}
          </div>
        )}
        {filteredNodes.map(node => {
          const lxdsCount = (node.instances || []).length;
          const isEditing = editingNodeId === node.id;
          const isLoading = loadingNodeId === node.id;

          return (
            <Card key={node.id} className="workspace-node">
              <div className="workspace-node-identity">
                <span className="console-metric-icon"><Server aria-hidden="true" /></span>
                <div className="flex-1 min-w-0" onClick={(e) => isEditing && e.stopPropagation()}>
                  {isEditing ? (
                    <div className="flex items-center gap-1.5">
                      <Input
                        type="text"
                        value={editingName}
                        onChange={(e) => setEditingName(e.target.value)}
                        className="min-w-0 flex-1"
                        aria-label={t('nodes.renameNode')}
                        autoFocus
                      />
                      <Button size="icon" className="size-7" aria-label="Save name" onClick={(e) => handleRenameNode(node.id, e)} disabled={isLoading}>
                        {isLoading ? <Loader2 className="size-3 animate-spin" /> : <Check className="size-3" />}
                      </Button>
                      <Button variant="ghost" size="icon" className="size-7" aria-label="Cancel rename" onClick={(e) => { e.stopPropagation(); setEditingNodeId(null); }} disabled={isLoading}>
                        <X className="size-3" />
                      </Button>
                    </div>
                  ) : (
                    <div>
                      <div className="flex items-center gap-2 group">
                        <h3 className="font-bold text-foreground"><Link to="/nodes/$nodeId" params={{ nodeId: node.id }} className="hover:underline">{node.name}</Link></h3>
                        <Button
                          variant="ghost"
                          size="icon"
                          className="entity-edit transition text-muted-foreground hover:text-primary"
                          title={t('nodes.renameNode')}
                          onClick={(e) => {
                            e.stopPropagation();
                            setEditingNodeId(node.id);
                            setEditingName(node.name);
                          }}
                        >
                          <Edit2 className="size-3" />
                        </Button>
                      </div>

                    </div>
                  )}
                </div>
              </div>
              <dl className="node-list-facts">
                <div className="node-list-address"><dt>{t('console.address')}</dt><dd>{node.custom_ip_domain || node.ip || '—'}</dd></div>
                <div><dt>{t('console.status')}</dt><dd><Badge variant={node.status === 'online' ? 'success' : 'outline'}>{t(node.status === 'online' ? 'common.online' : 'common.offline')}</Badge></dd></div>
                <div><dt>{t('console.nodeRole')}</dt><dd>{t(node.is_master ? 'common.master' : 'common.worker')}</dd></div>
                <div><dt>{t('console.nodeInstances')}</dt><dd>{lxdsCount}</dd></div>
              </dl>
              <Link className="node-list-open" to="/nodes/$nodeId" params={{ nodeId: node.id }} aria-label={t('console.openNode', { name: node.name })}>
                <ArrowRight aria-hidden="true" />
              </Link>
            </Card>
          );
        })}
      </div>
    </div>
  );
}

export default NodesPage;
