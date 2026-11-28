import React, { useState, useEffect, Suspense, lazy } from 'react';
import { createRootRoute, createRoute, createRouter, RouterProvider, Outlet, Navigate } from '@tanstack/react-router';
import { RefreshCw } from 'lucide-react';
import { useI18n } from './i18n';
import { useTheme } from './theme';
import { ProtectedLayout } from './components/layout/ProtectedLayout';

const DashboardPage = lazy(() => import('./pages/DashboardPage'));
const MonitoringPage = lazy(() => import('./pages/MonitoringPage'));
const NodesPage = lazy(() => import('./pages/NodesPage'));
const NodeLXDsPage = lazy(() => import('./pages/NodeLXDsPage'));
const LXDDetailPage = lazy(() => import('./pages/LXDDetailPage'));
const SSHKeysAndTemplatesPage = lazy(() => import('./pages/SSHKeysAndTemplatesPage'));
const AuditLogsPage = lazy(() => import('./pages/AuditLogsPage'));
const ProfilePage = lazy(() => import('./pages/ProfilePage'));
const SettingsPage = lazy(() => import('./pages/SettingsPage'));
const LoginPage = lazy(() => import('./pages/LoginPage'));
const SetupPage = lazy(() => import('./pages/SetupPage'));

function PageLoader() {
  return (
    <div className="min-h-[50vh] flex items-center justify-center text-muted-foreground font-mono text-xs">
      <div className="flex items-center gap-3"><RefreshCw className="size-5 animate-spin text-primary" /><span>Loading...</span></div>
    </div>
  );
}

const rootRoute = createRootRoute({ component: () => <Outlet /> });

export default function App() {
  const { setLanguage } = useI18n();
  const { setTheme } = useTheme();
  const [setupRequired, setSetupRequired] = useState(false);
  const [token, setToken] = useState(localStorage.getItem('lxd_token') || '');
  const [user, setUser] = useState(() => { try { return JSON.parse(localStorage.getItem('lxd_user') || 'null'); } catch { return null; } });
  const [authLoading, setAuthLoading] = useState(true);

  useEffect(() => {
    fetch('/api/auth/status').then(r => r.json()).then(d => {
      if (!d.setup_completed) setSetupRequired(true);
      if (d.language && !localStorage.getItem('lxd_lang')) setLanguage(d.language);
      if (d.theme && !localStorage.getItem('lxd_theme')) setTheme(d.theme);
    }).catch(console.error).finally(() => setAuthLoading(false));
  }, [setLanguage, setTheme]);

  const handleLoginSuccess = (t, u) => { setSetupRequired(false); setToken(t); setUser(u); localStorage.setItem('lxd_token', t); localStorage.setItem('lxd_user', JSON.stringify(u)); };
  const handleLogout = () => { setToken(''); setUser(null); localStorage.removeItem('lxd_token'); localStorage.removeItem('lxd_user'); };

  if (authLoading) return (
    <div className="min-h-screen bg-background flex items-center justify-center text-muted-foreground font-mono text-xs">
      <div className="flex items-center gap-3"><RefreshCw className="size-5 animate-spin text-primary" /><span>Initializing Space LXD Engine...</span></div>
    </div>
  );

  const guard = (el) => setupRequired ? <Navigate to="/setup" replace /> : !token ? <Navigate to="/login" replace /> : el;
  const Lazy = (C, extra) => () => guard(<Suspense fallback={<PageLoader />}><C {...extra} /></Suspense>);

  // TanStack wants flat createRoute with proper parents; build explicitly:
  const protectedParent = createRoute({ getParentRoute: () => rootRoute, path: '/', component: () => guard(<ProtectedLayout user={user} onLogout={handleLogout} />) });
  const childDefs = [
    ['/', Lazy(DashboardPage)],
    ['monitoring', Lazy(MonitoringPage)],
    ['nodes', Lazy(NodesPage)],
    ['nodes/$nodeId', Lazy(NodeLXDsPage)],
    ['lxds', () => <Navigate to="/nodes" replace />],
    ['lxds/$nodeId/$lxdName', Lazy(LXDDetailPage)],
    ['templates', Lazy(SSHKeysAndTemplatesPage)],
    ['logs', Lazy(AuditLogsPage)],
    ['profile', Lazy(ProfilePage, { user })],
    ['settings', Lazy(SettingsPage)],
  ].map(([path, component]) => createRoute({ getParentRoute: () => protectedParent, path, component }));

  const router = createRouter({
    routeTree: rootRoute.addChildren([
      createRoute({ getParentRoute: () => rootRoute, path: '/setup', component: () => (setupRequired ? <SetupPage onSetupComplete={handleLoginSuccess} /> : <Navigate to="/" replace />) }),
      createRoute({ getParentRoute: () => rootRoute, path: '/login', component: () => (!token ? <LoginPage onLoginSuccess={handleLoginSuccess} /> : <Navigate to="/" replace />) }),
      protectedParent.addChildren(childDefs),
      createRoute({ getParentRoute: () => rootRoute, path: '$', component: () => <Navigate to="/" replace /> }),
    ]),
    defaultPreload: 'intent',
  });

  return <Suspense fallback={<PageLoader />}><RouterProvider router={router} /></Suspense>;
}
