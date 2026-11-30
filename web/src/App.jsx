import React, { useEffect, useMemo, useCallback, Suspense, lazy } from 'react';
import { createRootRoute, createRoute, createRouter, RouterProvider, Outlet, Navigate } from '@tanstack/react-router';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { apiQuery } from './utils/queries';
import { DataError, PageSkeleton } from './components/ui/loading';
import { useI18n } from './i18n';
import { useTheme } from './theme';
import { AuthLayout } from './components/layout/AuthLayout';
import { AuthContext, useAuth } from './utils/authContext';

const ProtectedLayout = lazy(() => import('./components/layout/ProtectedLayout'));
const DashboardPage = lazy(() => import('./pages/DashboardPage'));
const MonitoringPage = lazy(() => import('./pages/MonitoringPage'));
const NodesPage = lazy(() => import('./pages/NodesPage'));
const NodeLXDsPage = lazy(() => import('./pages/NodeLXDsPage'));
const LXDDetailPage = lazy(() => import('./pages/LXDDetailPage'));
const CompatibilityPage = lazy(() => import('./pages/CompatibilityPage'));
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
  const { setupRequired, user } = useAuth();
  if (setupRequired) return <Navigate to="/setup" replace />;
  if (!user) return <Navigate to="/login" replace />;
  return <Suspense fallback={<PageSkeleton kind="overview" />}><ProtectedLayout /></Suspense>;
}

function SetupRoute() {
  const { setupRequired, onLoginSuccess } = useAuth();
  if (!setupRequired) return <Navigate to="/" replace />;
  return <Suspense fallback={<AuthLayout setup><PageSkeleton kind="auth" /></AuthLayout>}><SetupPage onSetupComplete={onLoginSuccess} /></Suspense>;
}

function LoginRoute() {
  const { user, onLoginSuccess } = useAuth();
  if (user) return <Navigate to="/" replace />;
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
    createRoute({ getParentRoute: () => appLayoutRoute, path: 'compatibility', component: page(CompatibilityPage, 'nodes') }),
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
  const user = authStatus.data?.user ?? null;
  useEffect(() => {
    const { language, theme } = authStatus.data ?? {};
    if (language && !localStorage.getItem('lxd_lang')) setLanguage(language);
    if (theme && !localStorage.getItem('lxd_theme')) setTheme(theme);
  }, [authStatus.data, setLanguage, setTheme]);

  const handleLoginSuccess = useCallback((user) => {
    queryClient.setQueryData(['auth-status'], previous => ({ ...previous, setup_completed: true, user }));
  }, [queryClient]);

  const handleLogout = useCallback(async () => {
    const response = await fetch('/api/auth/logout', { method: 'POST' });
    if (!response.ok) throw new Error('Logout failed');
    await queryClient.cancelQueries();
    queryClient.setQueryData(['auth-status'], previous => ({ ...previous, user: null }));
    queryClient.removeQueries({ predicate: query => query.queryKey[0] !== 'auth-status' });
  }, [queryClient]);

  const auth = useMemo(
    () => ({ setupRequired, user, onLoginSuccess: handleLoginSuccess, onLogout: handleLogout }),
    [setupRequired, user, handleLoginSuccess, handleLogout],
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
