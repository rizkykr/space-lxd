import React, { useState, useEffect } from 'react';
import { MobileDrawer } from './MobileDrawer';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { apiQuery, clusterKey, requestJSON } from '../../utils/queries';
import { Outlet } from '@tanstack/react-router';
import { OutletContext } from '../../utils/outletContext';
import { Sidebar } from './Sidebar';
import { TopHeader } from './TopHeader';
import { AddNodeModal } from '../modals/AddNodeModal';
import { CreateLXDModal } from '../modals/CreateLXDModal';
import { WelcomeModal } from '../modals/WelcomeModal';
import { AlertCircle, Check } from 'lucide-react';
import { wsUrl } from '../../utils/api';
import { useI18n } from '../../i18n';
import { useAuth } from '../../utils/authContext';

const emptyNodes = [];

export function ProtectedLayout() {
  const { t } = useI18n();
  const { user, onLogout } = useAuth();
  const queryClient = useQueryClient();
  const [useSnapshotFallback, setUseSnapshotFallback] = useState(false);
  const [connected, setConnected] = useState(false);
  const cluster = useQuery(apiQuery(clusterKey, '/api/nodes', {
    enabled: useSnapshotFallback && !connected,
    staleTime: Infinity,
    queryFn: async ({ signal }) => {
      const snapshot = await requestJSON('/api/nodes', { signal });
      if (!Array.isArray(snapshot)) throw new Error('Invalid cluster snapshot');
      return snapshot;
    },
  }));
  const nodes = cluster.data ?? emptyNodes;
  const [showAddNodeModal, setShowAddNodeModal] = useState(false);
  const [createTarget, setCreateTarget] = useState(null);
  const [showWelcomeModal, setShowWelcomeModal] = useState(false);
  const [mobileNavOpen, setMobileNavOpen] = useState(false);
  const [joinTokenData, setJoinTokenData] = useState(null);
  const [toasts, setToasts] = useState([]);

  useEffect(() => {
    const hasSeenWelcome = localStorage.getItem('space_lxd_welcome_seen');
    if (!hasSeenWelcome) {
      setShowWelcomeModal(true);
    }
  }, []);

  const addToast = (type, message) => {
    const id = Date.now();
    setToasts(prev => [...prev, { id, type, message }]);
    setTimeout(() => {
      setToasts(prev => prev.filter(t => t.id !== id));
    }, 4000);
  };

  useEffect(() => {
    const commit = sessionStorage.getItem('space_lxd_updated_commit');
    if (!commit) return;
    sessionStorage.removeItem('space_lxd_updated_commit');
    addToast('success', t('header.updateSuccessToast', { v: commit }));
  }, [t]);

  useEffect(() => {
    if (!mobileNavOpen) return;
    const desktop = matchMedia('(min-width: 64rem)');
    const closeOnDesktop = () => { if (desktop.matches) setMobileNavOpen(false); };
    closeOnDesktop();
    desktop.addEventListener('change', closeOnDesktop);
    return () => desktop.removeEventListener('change', closeOnDesktop);
  }, [mobileNavOpen]);

  // Use HTTP once as a fallback when the first realtime snapshot is delayed.
  useEffect(() => {
    let socket;
    let retryTimer;
    let closed = false;
    const fallbackTimer = setTimeout(() => setUseSnapshotFallback(true), 3500);

    const connect = () => {
      socket = new WebSocket(wsUrl('/ws/dashboard'));
      socket.onmessage = (event) => {
        try {
          const data = JSON.parse(event.data);
          if (Array.isArray(data)) {
            clearTimeout(fallbackTimer);
            void queryClient.cancelQueries({ queryKey: clusterKey }, { revert: false });
            queryClient.setQueryData(clusterKey, data);
            setConnected(true);
          }
        } catch (e) {}
      };
      socket.onclose = () => {
        setConnected(false);
        setUseSnapshotFallback(true);
        if (!closed) {
          void queryClient.invalidateQueries({ queryKey: ['auth-status'] });
          retryTimer = setTimeout(connect, 5000);
        }
      };
      socket.onerror = () => socket && socket.close();
    };

    connect();
    return () => {
      closed = true;
      clearTimeout(retryTimer);
      clearTimeout(fallbackTimer);
      if (socket) {
        socket.onclose = null;
        socket.close();
      }
    };
  }, [queryClient]);

  const handleOpenAddNode = async () => {
    try {
      const res = await fetch('/api/nodes/join-token', { method: 'POST' });
      if (res.ok) {
        const data = await res.json();
        setJoinTokenData(data);
        setShowAddNodeModal(true);
      } else {
        addToast('error', t('addnode.joinFailed'));
      }
    } catch (e) {
      addToast('error', e.message);
    }
  };

  return (
    <div className="console-shell">
      <a href="#main" className="console-skip">{t('console.skip')}</a>
      {/* Desktop Persistent Sidebar Navigation */}
      <Sidebar className="hidden lg:flex" />

      {/* Mobile Off-Canvas Canvas Sidebar Drawer (Single Clean Edge-to-Edge Layer) */}
      {mobileNavOpen && (
        <MobileDrawer label={t('console.navigation')} onClose={() => setMobileNavOpen(false)} />
      )}

      {/* Main Content Viewport */}
      <div className="console-body">
        <TopHeader
          user={user}
          navigationOpen={mobileNavOpen}
          onLogout={() => onLogout().catch(() => addToast('error', t('header.logoutFailed')))}
          onToggleMobileNav={() => setMobileNavOpen(prev => !prev)}
        />

        <main id="main" tabIndex={-1} className="console-main">
          <OutletContext.Provider
            value={{
              nodes,
              connected,
              clusterSampleAt: cluster.dataUpdatedAt,
              clusterPending: !cluster.data && !cluster.isError,
              clusterError: !cluster.data && cluster.isError,
              retryCluster: cluster.refetch,
              addToast,
              onOpenAddNode: handleOpenAddNode,
              onOpenCreateLXD: (target) => {
                // Only a node id string or a wizard config object is accepted:
                // onClick handlers forward the React event, and its `type`
                // ("click") must never become the instance type.
                if (typeof target === 'string') {
                  setCreateTarget({ nodeId: target });
                } else if (target && typeof target === 'object' &&
                  (typeof target.nodeId === 'string' || typeof target.templatePreset === 'string')) {
                  setCreateTarget(target);
                } else {
                  setCreateTarget({ nodeId: '' });
                }
              }
            }}
          >
            <Outlet />
          </OutletContext.Provider>
        </main>
      </div>

      {/* Floating Toast Notification Stack */}
      <div aria-live="polite" aria-atomic="false" className="fixed bottom-5 right-5 z-50 flex flex-col gap-2 pointer-events-none max-w-sm w-full px-4 sm:px-0">
        {toasts.map(toast => (
          <div
            key={toast.id}
            role="alert"
            className={`pointer-events-auto p-3.5 rounded-lg border shadow-lg flex items-center gap-3 font-mono text-xs animate-slide-up ${
              toast.type === 'error'
                ? 'bg-destructive/90 text-destructive-foreground border-destructive/50'
                : 'bg-emerald-600/90 text-white border-emerald-400/50'
            }`}
          >
            {toast.type === 'error' ? <AlertCircle className="size-4 shrink-0" /> : <Check className="size-4 shrink-0" />}
            <span>{toast.message}</span>
          </div>
        ))}
      </div>

      {/* Modals */}
      {showWelcomeModal && (
        <WelcomeModal onClose={() => setShowWelcomeModal(false)} />
      )}

      {showAddNodeModal && joinTokenData && (
        <AddNodeModal joinTokenData={joinTokenData} nodes={nodes} onClose={() => setShowAddNodeModal(false)} />
      )}

      {createTarget !== null && (
        <CreateLXDModal
          nodes={nodes}
          initialNodeId={createTarget?.nodeId || ''}
          initialConfig={createTarget}
          onClose={() => setCreateTarget(null)}
        />
      )}
    </div>
  );
}

export default ProtectedLayout;
