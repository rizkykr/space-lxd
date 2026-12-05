import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { apiQuery } from '../../utils/queries';
import { useLocation, useNavigate } from '@tanstack/react-router';
import { Button } from '../ui/primitives';
import {
  LogOut, ArrowUpCircle, Loader2, X,
  Sun, Moon, Monitor, Menu, ChevronDown, UserRound
} from 'lucide-react';
import { Avatar, AvatarFallback } from '../ui/avatar';
import {
  DropdownMenu, DropdownMenuContent, DropdownMenuGroup, DropdownMenuItem,
  DropdownMenuLabel, DropdownMenuRadioGroup, DropdownMenuRadioItem, DropdownMenuSeparator, DropdownMenuTrigger,
} from '../ui/dropdown-menu';
import { useI18n } from '../../i18n';
import { useTheme } from '../../theme';
import { DialogClose, NativeDialog } from '../ui/native-dialog';
import {
  createUpdateProgress,
  failUpdateProgress,
  finishUpdateProgress,
  updateProgressFromLines,
} from '../../utils/systemUpdateProgress';

export function TopHeader({ user, navigationOpen, onLogout, onToggleMobileNav }) {
  const { t } = useI18n();
  const { theme, setTheme } = useTheme();
  const location = useLocation();
  const navigate = useNavigate();
  const username = user?.username || 'admin';

  const { data: versionInfo, isFetching: checkingVersion, isError: versionError, refetch: checkVersion } = useQuery(apiQuery(['system-version'], '/api/system/version', {
    staleTime: 60_000,
    refetchInterval: 60_000,
  }));
  const [showUpdateModal, setShowUpdateModal] = useState(false);
  const [updating, setUpdating] = useState(false);
  const [updateProgress, setUpdateProgress] = useState(null);
  const updateDisabled = versionInfo?.dashboard_update_enabled === false;
  const versionKnown = Boolean(versionInfo?.current_commit && versionInfo.current_commit !== 'v1.0.0' && versionInfo.latest_commit);
  const upToDate = !versionError && versionKnown && !versionInfo.has_update;
  const openUpdate = () => {
    setShowUpdateModal(true);
    void checkVersion();
  };
  const handleStartUpdate = async () => {
    setUpdating(true);
    const queuedProgress = createUpdateProgress(t);
    setUpdateProgress(queuedProgress);
    try {
      const res = await fetch('/api/system/update', { method: 'POST' });
      if (!res.ok) throw new Error((await res.text()).trim() || t('header.failedStream'));

      if (res.status === 202) {
        const previous = await res.json();
        setUpdateProgress(queuedProgress);
        const deadline = Date.now() + 31 * 60_000;
        let complete = false;
        while (Date.now() < deadline) {
          await new Promise(resolve => setTimeout(resolve, 2000));
          // The API is briefly unavailable while the updater restarts the master.
          const statusResponse = await fetch('/api/system/update', { cache: 'no-store', signal: AbortSignal.timeout(10000) }).catch(() => null);
          if (statusResponse?.status === 401 || statusResponse?.status === 403) throw new Error(t('header.updateSession'));
          if (!statusResponse?.ok) continue;
          const status = await statusResponse.json().catch(() => null);
          if (!status?.id || status.id === previous.id) continue;
          if (status.log) {
            setUpdateProgress(current => updateProgressFromLines(status.log.split('\n'), current, t));
          }
          if (status.state === 'failed') {
            const reason = status.result ? ` (${status.result})` : '';
            throw new Error(`${t('header.updateServiceFailed')}${reason}`);
          }
          if (status.state === 'succeeded') {
            complete = true;
            break;
          }
        }
        if (!complete) throw new Error(t('header.updateStatusTimeout'));
      } else {
        if (!res.body) throw new Error(t('header.failedStream'));
        const reader = res.body.getReader();
        const decoder = new TextDecoder();
        let buffer = '';
        let complete = false;
        const appendLines = (lines) => {
          const messages = lines.map(line => line.trim()).filter(Boolean);
          if (messages.includes('SPACE_LXD_UPDATE_COMPLETE')) complete = true;
          setUpdateProgress(current => updateProgressFromLines(
            messages.filter(line => line !== 'SPACE_LXD_UPDATE_COMPLETE'), current, t,
          ));
        };
        while (true) {
          const { value, done } = await reader.read();
          if (done) break;
          buffer += decoder.decode(value, { stream: true });
          const lines = buffer.split('\n');
          buffer = lines.pop() || '';
          appendLines(lines);
        }
        appendLines([buffer + decoder.decode()]);
        if (!complete) throw new Error(t('header.updateUnconfirmed'));
      }

      setUpdateProgress({
        stage: t('header.progressVerify'),
        detail: t('header.progressVerifyDetail'),
        step: '',
        percent: 96,
      });
      const previousCommit = versionInfo?.current_commit;
      const deadline = Date.now() + 90_000;
      let installedCommit = '';
      while (Date.now() < deadline) {
        const response = await fetch('/api/system/version', {
          cache: 'no-store',
          signal: AbortSignal.timeout(10_000),
        }).catch(() => null);
        if (response?.ok) {
          const info = await response.json().catch(() => null);
          if (info?.current_commit && info.current_commit !== previousCommit) {
            installedCommit = info.current_commit;
            break;
          }
        }
        await new Promise(resolve => setTimeout(resolve, 2000));
      }
      if (!installedCommit) throw new Error(t('header.updateVerifyTimeout'));

      setUpdateProgress(finishUpdateProgress(t));
      try {
        sessionStorage.setItem('space_lxd_updated_commit', installedCommit);
      } catch {}
      window.location.reload();
    } catch (e) {
      setUpdateProgress(current => failUpdateProgress(e.message, current ?? queuedProgress, t));
    } finally {
      setUpdating(false);
    }
  };

  // Determine dynamic page title
  const getPageTitle = () => {
    const p = location.pathname;
    if (p === '/') return t('console.overviewNav');
    if (p === '/monitoring') return t('nav.monitoring');
    if (p === '/nodes') return t('nav.nodes');
    if (p.startsWith('/nodes/')) return t('nav.nodes');
    if (p.startsWith('/lxds/')) return 'LXD Container';
    if (p === '/ssh-keys') return t('nav.sshKeys');
    if (p === '/logs') return t('nav.logs');
    if (p === '/profile') return t('nav.profile');
    if (p === '/settings') return t('nav.settings');
    return 'Space LXD';
  };

  return (
    <>
      <header className="console-topbar">
        {/* Left Side: Mobile Menu Button & Current Page Title */}
        <div className="flex items-center gap-3 min-w-0">
          <button
            type="button"
            onClick={onToggleMobileNav}
            className="console-toggle lg:hidden"
            aria-label={t('console.navigation')}
            aria-expanded={navigationOpen}
          >
            <Menu className="size-4" aria-hidden="true" />
          </button>

          <div className="console-breadcrumb truncate">
            <span className="hidden sm:inline">Space LXD</span>
            <span className="hidden sm:inline" aria-hidden="true">/</span>
            <span className="font-bold text-sm sm:text-base text-foreground tracking-tight truncate">
              {getPageTitle()}
            </span>
          </div>

        </div>

        <div className="refine-topbar-tools">
          {versionInfo?.has_update && (
            <Button
              type="button"
              variant="ghost"
              size="sm"
              className="console-update-trigger"
              aria-label={t('header.updateAvailable', { v: versionInfo.latest_commit })}
              aria-haspopup="dialog"
              onClick={openUpdate}
            >
              <ArrowUpCircle aria-hidden="true" />
              <span>{t('header.updateLabel')}</span>
            </Button>
          )}

          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button variant="ghost" className="account-trigger" aria-label={`${username}, ${t('console.accountMenu')}`}>
                <Avatar aria-hidden="true"><AvatarFallback><UserRound className="size-4" /></AvatarFallback></Avatar>
                <span className="hidden max-w-28 truncate sm:inline">{username}</span>
                <ChevronDown data-icon="inline-end" aria-hidden="true" />
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end">
              <DropdownMenuLabel>{username}</DropdownMenuLabel>
              <DropdownMenuGroup>
                <DropdownMenuItem onSelect={() => navigate({ to: '/profile' })}>
                  <UserRound aria-hidden="true" />{t('nav.profile')}
                </DropdownMenuItem>
                <DropdownMenuItem onSelect={openUpdate} aria-haspopup="dialog">
                  <ArrowUpCircle aria-hidden="true" />{t('header.systemUpdate')}
                </DropdownMenuItem>
              </DropdownMenuGroup>
              <DropdownMenuSeparator />
              <DropdownMenuLabel>{t('theme.title')}</DropdownMenuLabel>
              <DropdownMenuRadioGroup value={theme} onValueChange={(value) => setTheme(value, true)}>
                {[['system', Monitor], ['light', Sun], ['dark', Moon]].map(([mode, Icon]) => (
                  <DropdownMenuRadioItem key={mode} value={mode}><Icon aria-hidden="true" />{t(`theme.${mode}`)}</DropdownMenuRadioItem>
                ))}
              </DropdownMenuRadioGroup>
              <DropdownMenuSeparator />
              <DropdownMenuGroup>
                <DropdownMenuItem data-destructive onSelect={onLogout}><LogOut aria-hidden="true" />{t('header.logout')}</DropdownMenuItem>
              </DropdownMenuGroup>
            </DropdownMenuContent>
          </DropdownMenu>
        </div>
      </header>

      {/* Auto-Update Modal */}
      {showUpdateModal && (
        <NativeDialog onClose={() => setShowUpdateModal(false)} busy={updating} aria-labelledby="system-update-title" className="dialog-panel max-w-lg">
          <div className="bg-card border border-border rounded-xl p-4 sm:p-6 flex flex-col gap-4 relative">
            <DialogClose
              variant="ghost"
              size="icon"
              data-dialog-autofocus
              disabled={updating}
              aria-label={t('common.close')}
              className="absolute top-2 right-2 grid size-11 place-items-center rounded-md text-muted-foreground hover:bg-accent hover:text-foreground disabled:opacity-50"
            >
              <X className="size-4" />
            </DialogClose>

            <div className="flex items-center gap-3 pe-10">
              <div className="size-10 shrink-0 rounded-lg bg-amber-500/10 border border-amber-500/30 flex items-center justify-center text-amber-400">
                <ArrowUpCircle className="size-5" />
              </div>
              <div>
                <h3 id="system-update-title" className="font-semibold text-lg text-foreground">{t('header.autoUpdate')}</h3>
                <p className="text-xs text-muted-foreground font-mono">
                  {versionInfo?.current_commit && <>{t('header.installedCommit', { v: versionInfo.current_commit })}<br /></>}
                  {versionInfo?.latest_commit && t('header.latestCommit', { v: versionInfo.latest_commit })}
                </p>
              </div>
            </div>

            <p role="status" className="text-sm text-muted-foreground">
              {checkingVersion ? t('header.checkingVersion')
                : versionError || !versionKnown ? t('header.versionUnavailable')
                  : upToDate ? t('header.upToDate') : t('header.updateAvailable', { v: versionInfo.latest_commit })}
            </p>
            {updateDisabled && (
              <div className="space-y-2 rounded-lg border border-border p-3 text-sm text-muted-foreground">
                <p>{t('header.dashboardUpdateDisabled')}</p>
                <code className="block select-all whitespace-pre-wrap [overflow-wrap:anywhere]">sudo space-lxd update</code>
              </div>
            )}

            {versionInfo?.commit_message && (
              <div className="p-3 bg-muted/40 rounded-lg border border-border/50 text-xs font-mono text-muted-foreground">
                <span className="text-foreground font-semibold">{t('header.releaseNote')}: </span>
                {versionInfo.commit_message}
              </div>
            )}

            {updateProgress && (
              <div className="space-y-2 rounded-lg border border-border bg-muted/40 p-3" role="status" aria-live="polite" aria-atomic="true">
                <div className="flex min-w-0 items-center justify-between gap-3 text-sm">
                  <span className="truncate font-medium text-foreground">{updateProgress.stage}</span>
                  <span className="shrink-0 text-xs text-muted-foreground">
                    {updateProgress.step || `${updateProgress.percent}%`}
                  </span>
                </div>
                <div className="flex items-center gap-3">
                  <progress
                    className="w-full accent-emerald-500"
                    aria-label={t('header.progressLabel')}
                    max={100}
                    value={updateProgress.percent}
                  />
                  <span className="shrink-0 text-xs tabular-nums text-muted-foreground" aria-hidden="true">
                    {updateProgress.percent}%
                  </span>
                </div>
                <p className="truncate text-xs text-muted-foreground" title={updateProgress.detail}>
                  {updateProgress.detail}
                </p>
              </div>
            )}

            <div className="flex flex-wrap items-center justify-end gap-2 pt-2">
              <DialogClose
                variant="outline"
                size="sm"
                disabled={updating}
              >
                {t('header.close')}
              </DialogClose>

              <Button
                variant="default"
                size="sm"
                onClick={handleStartUpdate}
                disabled={updating || updateDisabled || upToDate || checkingVersion}
                className="min-h-11"
              >
                {updating ? (
                  <>
                    <Loader2 className="size-3.5 animate-spin mr-1.5" />
                    <span>{t('header.updating')}</span>
                  </>
                ) : (
                  <>
                    <ArrowUpCircle className="size-3.5 mr-1.5" />
                    <span>{t('header.updateNow')}</span>
                  </>
                )}
              </Button>
            </div>
          </div>
        </NativeDialog>
      )}
    </>
  );
}

export default TopHeader;
