import React, { useState, useEffect, useMemo, useCallback, Suspense, lazy } from 'react';
import { createRootRoute, createRoute, createRouter, RouterProvider, Outlet, Navigate } from '@tanstack/react-router';
import { RefreshCw } from 'lucide-react';
import { useI18n } from './i18n';
import { useTheme } from './theme';
import { ProtectedLayout } from './components/layout/ProtectedLayout';
import { AuthContext, useAuth } from './utils/authContext';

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

// Code-split a page behind the shared loader.
const page = (Component) => () => (
  <Suspense fallback={<PageLoader />}><Component /></Suspense>
);

function AppLayout() {
  const { setupRequired, token } = useAuth();
  if (setupRequired) return <Navigate to="/setup" replace />;
  if (!token) return <Navigate to="/login" replace />;
  return <ProtectedLayout />;
}

function SetupRoute() {
  const { setupRequired, onLoginSuccess } = useAuth();
  if (!setupRequired) return <Navigate to="/" replace />;
  return <SetupPage onSetupComplete={onLoginSuccess} />;
}

function LoginRoute() {
  const { token, onLoginSuccess } = useAuth();
  if (token) return <Navigate to="/" replace />;
  return <LoginPage onLoginSuccess={onLoginSuccess} />;
}

const rootRoute = createRootRoute({ component: () => <Outlet /> });

// Pathless layout route. A path of '/' here would collide with the index
// child below and make route building fail with "Duplicate routes found".
const appLayoutRoute = createRoute({
  getParentRoute: () => rootRoute,
  id: 'app',
  component: AppLayout,
});

const routeTree = rootRoute.addChildren([
  createRoute({ getParentRoute: () => rootRoute, path: '/setup', component: SetupRoute }),
  createRoute({ getParentRoute: () => rootRoute, path: '/login', component: LoginRoute }),
  appLayoutRoute.addChildren([
    createRoute({ getParentRoute: () => appLayoutRoute, path: '/', component: page(DashboardPage) }),
    createRoute({ getParentRoute: () => appLayoutRoute, path: 'monitoring', component: page(MonitoringPage) }),
    createRoute({ getParentRoute: () => appLayoutRoute, path: 'nodes', component: page(NodesPage) }),
    createRoute({ getParentRoute: () => appLayoutRoute, path: 'nodes/$nodeId', component: page(NodeLXDsPage) }),
    createRoute({ getParentRoute: () => appLayoutRoute, path: 'lxds', component: () => <Navigate to="/nodes" replace /> }),
    createRoute({ getParentRoute: () => appLayoutRoute, path: 'lxds/$nodeId/$lxdName', component: page(LXDDetailPage) }),
    createRoute({ getParentRoute: () => appLayoutRoute, path: 'templates', component: page(SSHKeysAndTemplatesPage) }),
    createRoute({ getParentRoute: () => appLayoutRoute, path: 'logs', component: page(AuditLogsPage) }),
    createRoute({ getParentRoute: () => appLayoutRoute, path: 'profile', component: page(ProfilePage) }),
    createRoute({ getParentRoute: () => appLayoutRoute, path: 'settings', component: page(SettingsPage) }),
  ]),
  createRoute({ getParentRoute: () => rootRoute, path: '$', component: () => <Navigate to="/" replace /> }),
]);

const router = createRouter({ routeTree, defaultPreload: 'intent' });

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

  const handleLoginSuccess = useCallback((t, u) => {
    setSetupRequired(false);
    setToken(t);
    setUser(u);
    localStorage.setItem('lxd_token', t);
    localStorage.setItem('lxd_user', JSON.stringify(u));
  }, []);

  const handleLogout = useCallback(() => {
    setToken('');
    setUser(null);
    localStorage.removeItem('lxd_token');
    localStorage.removeItem('lxd_user');
  }, []);

  const auth = useMemo(
    () => ({ setupRequired, token, user, onLoginSuccess: handleLoginSuccess, onLogout: handleLogout }),
    [setupRequired, token, user, handleLoginSuccess, handleLogout],
  );

  if (authLoading) return (
    <div className="min-h-screen bg-background flex items-center justify-center text-muted-foreground font-mono text-xs">
      <div className="flex items-center gap-3"><RefreshCw className="size-5 animate-spin text-primary" /><span>Initializing Space LXD Engine...</span></div>
    </div>
  );

  return (
    <AuthContext.Provider value={auth}>
      <Suspense fallback={<PageLoader />}>
        <RouterProvider router={router} />
      </Suspense>
    </AuthContext.Provider>
  );
}
