import React, { useState, useEffect, useRef } from 'react';
import { useFocusTrap } from '../../utils/useFocusTrap';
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

export function ProtectedLayout() {
  const { t } = useI18n();
  const { user, onLogout } = useAuth();
  const [nodes, setNodes] = useState([]);
  const [connected, setConnected] = useState(false);
  const navigationRef = useRef(null);
  const [showAddNodeModal, setShowAddNodeModal] = useState(false);
  const [createTarget, setCreateTarget] = useState(null);
  const [showWelcomeModal, setShowWelcomeModal] = useState(false);
  const [mobileNavOpen, setMobileNavOpen] = useState(false);
  useFocusTrap(navigationRef, mobileNavOpen);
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
    if (!mobileNavOpen) return;
    const onKey = (e) => { if (e.key === 'Escape') setMobileNavOpen(false); };
    document.addEventListener('keydown', onKey);
    return () => document.removeEventListener('keydown', onKey);
  }, [mobileNavOpen]);

  // Realtime cluster state: pushed exclusively over the dashboard WebSocket
  // (no HTTP polling / manual refresh).
  useEffect(() => {
    let socket;
    let retryTimer;
    let closed = false;

    const connect = () => {
      socket = new WebSocket(wsUrl('/ws/dashboard'));
      socket.onmessage = (event) => {
        try {
          const data = JSON.parse(event.data);
          if (Array.isArray(data)) { setNodes(data); setConnected(true); }
        } catch (e) {}
      };
      socket.onclose = () => {
        setConnected(false);
        if (!closed) retryTimer = setTimeout(connect, 5000);
      };
      socket.onerror = () => socket && socket.close();
    };

    connect();
    return () => {
      closed = true;
      clearTimeout(retryTimer);
      if (socket) {
        socket.onclose = null;
        socket.close();
      }
    };
  }, []);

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
        <div className="console-drawer lg:hidden">
          {/* Backdrop Blur Overlay */}
          <div
            aria-hidden="true"
            className="console-scrim"
            onClick={() => setMobileNavOpen(false)}
          />

          {/* Sliding Canvas Drawer */}
          <div ref={navigationRef} role="dialog" aria-modal="true" aria-label={t('console.navigation')} className="console-drawer-panel">
            <Sidebar
              onNavigate={() => setMobileNavOpen(false)}
              onClose={() => setMobileNavOpen(false)}
              isMobile
            />
          </div>
        </div>
      )}

      {/* Main Content Viewport */}
      <div className="console-body">
        <TopHeader
          user={user}
          navigationOpen={mobileNavOpen}
          connected={connected}
          onLogout={onLogout}
          onToggleMobileNav={() => setMobileNavOpen(prev => !prev)}
        />

        <main id="main" tabIndex={-1} className="console-main">
          <OutletContext.Provider
            value={{
              nodes,
              connected,
              addToast,
              onOpenAddNode: handleOpenAddNode,
              onOpenCreateLXD: (nodeId) => setCreateTarget(typeof nodeId === 'string' ? nodeId : '')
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
          initialNodeId={createTarget}
          onClose={() => setCreateTarget(null)}
          addToast={addToast}
        />
      )}
    </div>
  );
}

export default ProtectedLayout;
