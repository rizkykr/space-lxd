import React, { useState, useEffect } from 'react';
import { useLocation, useNavigate } from '@tanstack/react-router';
import { Button, Badge } from '../ui/primitives';
import {
  LogOut, ArrowUpCircle, CheckCircle2, Loader2, X,
  Sun, Moon, Monitor, Menu, ChevronDown, UserRound
} from 'lucide-react';
import { Avatar, AvatarFallback } from '../ui/avatar';
import {
  DropdownMenu, DropdownMenuContent, DropdownMenuGroup, DropdownMenuItem,
  DropdownMenuLabel, DropdownMenuRadioGroup, DropdownMenuRadioItem, DropdownMenuSeparator, DropdownMenuTrigger,
} from '../ui/dropdown-menu';
import { useI18n } from '../../i18n';
import { useTheme } from '../../theme';

export function TopHeader({ user, navigationOpen, onLogout, onToggleMobileNav }) {
  const { t } = useI18n();
  const { theme, setTheme } = useTheme();
  const location = useLocation();
  const navigate = useNavigate();
  const username = user?.username || 'admin';

  const [versionInfo, setVersionInfo] = useState(null);
  const [showUpdateModal, setShowUpdateModal] = useState(false);
  const [updating, setUpdating] = useState(false);
  const [updateLogs, setUpdateLogs] = useState([]);
  const [updateSuccess, setUpdateSuccess] = useState(false);

  useEffect(() => {
    fetchVersionInfo();
    const interval = setInterval(fetchVersionInfo, 30000);
    return () => clearInterval(interval);
  }, []);

  const fetchVersionInfo = async () => {
    try {
      const res = await fetch('/api/system/version');
      if (res.ok) {
        const data = await res.json();
        setVersionInfo(data);
      }
    } catch (e) {
      console.error('Failed to check version:', e);
    }
  };

  const handleStartUpdate = async () => {
    setUpdating(true);
    setUpdateLogs([t('header.commence')]);
    setUpdateSuccess(false);

    try {
      const res = await fetch('/api/system/update', { method: 'POST' });
      if (!res.ok) throw new Error((await res.text()).trim() || t('header.failedStream'));

      if (res.status === 202) {
        const previous = await res.json();
        setUpdateLogs(prev => [...prev, t('header.updateQueued')]);
        const deadline = Date.now() + 16 * 60_000;
        let complete = false;
        while (Date.now() < deadline) {
          await new Promise(resolve => setTimeout(resolve, 2000));
          // The API is briefly unavailable while the updater restarts the master.
          const statusResponse = await fetch('/api/system/update', { cache: 'no-store' }).catch(() => null);
          if (statusResponse?.status === 401 || statusResponse?.status === 403) throw new Error(t('header.updateSession'));
          if (!statusResponse?.ok) continue;
          const status = await statusResponse.json().catch(() => null);
          if (!status?.id || status.id === previous.id) continue;
          if (status.state === 'failed') throw new Error(t('header.updateServiceFailed'));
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
          setUpdateLogs(prev => [...prev, ...messages.filter(line => line !== 'SPACE_LXD_UPDATE_COMPLETE')]);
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

      setUpdateSuccess(true);
      setTimeout(() => window.location.reload(), 1500);
    } catch (e) {
      setUpdateLogs((prev) => [...prev, `❌ Error: ${e.message}`]);
      setUpdateSuccess(false);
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
    if (p === '/templates') return t('nav.templates');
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

          {versionInfo?.has_update && (
            <button
              onClick={() => setShowUpdateModal(true)}
              className="hidden sm:flex items-center gap-1.5 px-2.5 py-1 text-xs font-mono font-medium text-amber-400 bg-amber-500/10 border border-amber-500/30 rounded-full hover:bg-amber-500/20 transition-all truncate shrink-0 ml-2"
            >
              <ArrowUpCircle className="size-3.5 shrink-0" />
              <span>{t('header.updateAvailable', { v: versionInfo.latest_commit })}</span>
            </button>
          )}
        </div>

        {/* Right Side: Theme Dropdown, Refresh, User & Logout */}
        <div className="refine-topbar-tools">
          {versionInfo?.has_update && (
            <button
              onClick={() => setShowUpdateModal(true)}
              className="sm:hidden p-1.5 text-amber-400 bg-amber-500/10 border border-amber-500/30 rounded-lg hover:bg-amber-500/20 transition-all"
              title={t('header.updateAvailable', { v: versionInfo.latest_commit })}
            >
              <ArrowUpCircle className="size-4" />
            </button>
          )}

          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button variant="ghost" className="account-trigger" aria-label={t('console.accountMenu')}>
                <Avatar><AvatarFallback>{username.slice(0, 1).toUpperCase()}</AvatarFallback></Avatar>
                <span className="hidden sm:inline">{username}</span>
                <ChevronDown data-icon="inline-end" aria-hidden="true" />
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end">
              <DropdownMenuLabel>{username}</DropdownMenuLabel>
              <DropdownMenuGroup>
                <DropdownMenuItem onSelect={() => navigate({ to: '/profile' })}>
                  <UserRound aria-hidden="true" />{t('nav.profile')}
                </DropdownMenuItem>
              </DropdownMenuGroup>
              <DropdownMenuSeparator />
              <DropdownMenuLabel>{t('theme.title')}</DropdownMenuLabel>
              <DropdownMenuRadioGroup value={theme} onValueChange={setTheme}>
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
        <div className="fixed inset-0 z-50 bg-black/70 backdrop-blur-sm flex items-center justify-center p-4">
          <div className="console-dialog bg-card border border-border rounded-xl p-6 max-w-lg w-full flex flex-col gap-4 relative">
            <button
              onClick={() => !updating && setShowUpdateModal(false)}
              disabled={updating}
              className="absolute top-4 right-4 text-muted-foreground hover:text-foreground disabled:opacity-50"
            >
              <X className="size-4" />
            </button>

            <div className="flex items-center gap-3">
              <div className="size-10 rounded-lg bg-amber-500/10 border border-amber-500/30 flex items-center justify-center text-amber-400">
                <ArrowUpCircle className="size-5" />
              </div>
              <div>
                <h3 className="font-semibold text-lg text-foreground">{t('header.autoUpdate')}</h3>
                <p className="text-xs text-muted-foreground font-mono">
                  {t('header.latestCommit', { v: versionInfo?.latest_commit || 'main' })}
                </p>
              </div>
            </div>

            {versionInfo?.commit_message && (
              <div className="p-3 bg-muted/40 rounded-lg border border-border/50 text-xs font-mono text-muted-foreground">
                <span className="text-foreground font-semibold">{t('header.releaseNote')}: </span>
                {versionInfo.commit_message}
              </div>
            )}

            {updateLogs.length > 0 && (
              <div className="bg-black/80 rounded-lg p-3 border border-border font-mono text-xs h-40 overflow-y-auto space-y-1 text-zinc-300">
                {updateLogs.map((log, idx) => (
                  <div key={idx} className="leading-relaxed">
                    {log}
                  </div>
                ))}
              </div>
            )}

            <div className="flex items-center justify-end gap-3 pt-2">
              <Button
                variant="outline"
                size="sm"
                onClick={() => setShowUpdateModal(false)}
                disabled={updating}
              >
                {t('header.close')}
              </Button>

              <Button
                variant="default"
                size="sm"
                onClick={handleStartUpdate}
                disabled={updating || updateSuccess}
                className="bg-amber-500 hover:bg-amber-600 text-black font-semibold"
              >
                {updating ? (
                  <>
                    <Loader2 className="size-3.5 animate-spin mr-1.5" />
                    <span>{t('header.updating')}</span>
                  </>
                ) : updateSuccess ? (
                  <>
                    <CheckCircle2 className="size-3.5 mr-1.5 text-emerald-950" />
                    <span>{t('header.reloading')}</span>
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
        </div>
      )}
    </>
  );
}

export default TopHeader;
