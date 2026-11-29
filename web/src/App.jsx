import React, { useState, useEffect, useMemo, useCallback, Suspense, lazy } from 'react';
import { createRootRoute, createRoute, createRouter, RouterProvider, Outlet, Navigate } from '@tanstack/react-router';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { apiQuery } from './utils/queries';
import { DataError, PageSkeleton } from './components/ui/loading';
import { useI18n } from './i18n';
import { useTheme } from './theme';
import { AuthLayout } from './components/layout/AuthLayout';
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

const page = (Component, kind) => () => (
  <Suspense fallback={<PageSkeleton kind={kind} />}><Component /></Suspense>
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
  return <Suspense fallback={<AuthLayout setup><PageSkeleton kind="auth" /></AuthLayout>}><SetupPage onSetupComplete={onLoginSuccess} /></Suspense>;
}

function LoginRoute() {
  const { token, onLoginSuccess } = useAuth();
  if (token) return <Navigate to="/" replace />;
  return <Suspense fallback={<AuthLayout><PageSkeleton kind="auth" /></AuthLayout>}><LoginPage onLoginSuccess={onLoginSuccess} /></Suspense>;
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
    createRoute({ getParentRoute: () => appLayoutRoute, path: '/', component: page(DashboardPage, 'overview') }),
    createRoute({ getParentRoute: () => appLayoutRoute, path: 'monitoring', component: page(MonitoringPage, 'monitoring') }),
    createRoute({ getParentRoute: () => appLayoutRoute, path: 'nodes', component: page(NodesPage, 'nodes') }),
    createRoute({ getParentRoute: () => appLayoutRoute, path: 'nodes/$nodeId', component: page(NodeLXDsPage, 'node') }),
    createRoute({ getParentRoute: () => appLayoutRoute, path: 'lxds', component: () => <Navigate to="/nodes" replace /> }),
    createRoute({ getParentRoute: () => appLayoutRoute, path: 'lxds/$nodeId/$lxdName', component: page(LXDDetailPage, 'instance') }),
    createRoute({ getParentRoute: () => appLayoutRoute, path: 'templates', component: page(SSHKeysAndTemplatesPage, 'keys') }),
    createRoute({ getParentRoute: () => appLayoutRoute, path: 'logs', component: page(AuditLogsPage, 'logs') }),
    createRoute({ getParentRoute: () => appLayoutRoute, path: 'profile', component: page(ProfilePage, 'profile') }),
    createRoute({ getParentRoute: () => appLayoutRoute, path: 'settings', component: page(SettingsPage, 'settings') }),
  ]),
  createRoute({ getParentRoute: () => rootRoute, path: '$', component: () => <Navigate to="/" replace /> }),
]);

const router = createRouter({ routeTree, defaultPreload: 'intent' });

export default function App() {
  const { setLanguage } = useI18n();
  const { setTheme } = useTheme();
  const queryClient = useQueryClient();
  const authStatus = useQuery(apiQuery(['auth-status'], '/api/auth/status', { staleTime: Infinity }));
  const setupRequired = authStatus.data?.setup_completed === false;
  const [token, setToken] = useState(localStorage.getItem('lxd_token') || '');
  const [user, setUser] = useState(() => { try { return JSON.parse(localStorage.getItem('lxd_user') || 'null'); } catch { return null; } });
  useEffect(() => {
    const { language, theme } = authStatus.data ?? {};
    if (language && !localStorage.getItem('lxd_lang')) setLanguage(language);
    if (theme && !localStorage.getItem('lxd_theme')) setTheme(theme);
  }, [authStatus.data, setLanguage, setTheme]);

  const handleLoginSuccess = useCallback((t, u) => {
    queryClient.setQueryData(['auth-status'], previous => ({ ...previous, setup_completed: true }));
    setToken(t);
    setUser(u);
    localStorage.setItem('lxd_token', t);
    localStorage.setItem('lxd_user', JSON.stringify(u));
  }, [queryClient]);

  const handleLogout = useCallback(() => {
    setToken('');
    setUser(null);
    localStorage.removeItem('lxd_token');
    localStorage.removeItem('lxd_user');
    queryClient.removeQueries({ predicate: query => query.queryKey[0] !== 'auth-status' });
  }, [queryClient]);

  const auth = useMemo(
    () => ({ setupRequired, token, user, onLoginSuccess: handleLoginSuccess, onLogout: handleLogout }),
    [setupRequired, token, user, handleLoginSuccess, handleLogout],
  );

  if (authStatus.isPending || (!authStatus.data && authStatus.isError)) return (
    <div className="mx-auto max-w-md p-5 pt-[15vh]">
      {authStatus.isPending ? <PageSkeleton kind="auth" /> : <DataError retry={authStatus.refetch} />}
    </div>
  );

  return (
    <AuthContext.Provider value={auth}>
      <RouterProvider router={router} />
    </AuthContext.Provider>
  );
}
