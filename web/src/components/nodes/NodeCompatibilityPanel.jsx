import React from 'react';
import { useQuery } from '@tanstack/react-query';
import {
  ShieldCheck, AlertTriangle, XCircle, RefreshCw, Cpu, Rocket, CheckCircle2, Box, Lock
} from 'lucide-react';
import { nodeActionQuery } from '../../utils/queries';
import { Card, CardContent, CardDescription, CardHeader, CardTitle, Button, Badge } from '../ui/primitives';
import { DataError, FormSkeleton } from '../ui/loading';
import { useI18n } from '../../i18n';

const TEMPLATE_META = {
  none: { labelKey: 'tpl.clean' },
  nginx: { labelKey: 'tpl.nginx' },
  python: { labelKey: 'tpl.python' },
  nodejs: { labelKey: 'tpl.nodejs' },
  docker: { labelKey: 'tpl.docker' },
};

function statusBadgeVariant(status) {
  if (status === 'ready' || status === 'pass') return 'success';
  if (status === 'partial' || status === 'warn' || status === 'outdated_agent') return 'warning';
  if (status === 'blocked' || status === 'fail') return 'destructive';
  return 'secondary';
}

function CheckIcon({ status }) {
  if (status === 'pass') return <CheckCircle2 className="size-4 text-emerald-500 shrink-0" aria-hidden="true" />;
  if (status === 'warn') return <AlertTriangle className="size-4 text-amber-500 shrink-0" aria-hidden="true" />;
  return <XCircle className="size-4 text-destructive shrink-0" aria-hidden="true" />;
}

export function NodeCompatibilityPanel({ nodeId, node, onOpenCreateLXD }) {
  const { t } = useI18n();
  const isOffline = node?.status === 'offline';

  const compatQuery = useQuery({
    ...nodeActionQuery(nodeId, 'get_compatibility'),
    enabled: Boolean(nodeId) && !isOffline,
    staleTime: 15_000,
  });

  if (isOffline) {
    return (
      <Card className="workspace-panel">
        <div role="status" className="rounded-lg border border-border bg-muted/40 px-4 py-3 text-xs text-muted-foreground">
          {t('compat.status.offline')}
        </div>
      </Card>
    );
  }

  if (compatQuery.isPending) {
    return (
      <Card className="workspace-panel">
        <FormSkeleton fields={4} />
      </Card>
    );
  }

  if (compatQuery.isError && !compatQuery.data) {
    return <DataError retry={compatQuery.refetch} />;
  }

  const report = compatQuery.data;
  if (!report) return null;

  const isOutdatedAgent = report.overall_status === 'outdated_agent';
  const caps = isOutdatedAgent ? {} : (report.capabilities || {});
  const canLaunch = Boolean(caps.can_create_container || caps.can_create_vm);
  const safeTemplates = Array.isArray(caps.safe_templates) ? caps.safe_templates : [];
  const blockedTemplates = caps.blocked_templates || {};
  const envKey = `compat.env.${report.host_environment || 'bare-metal'}`;

  const handleLaunchSafe = (templatePreset) => {
    if (!canLaunch) return;
    onOpenCreateLXD({
      nodeId,
      type: caps.recommended_type || (caps.can_create_container ? 'container' : 'virtual-machine'),
      templatePreset: templatePreset || caps.safe_defaults?.template_preset || 'none',
      safeOnly: true,
    });
  };

  return (
    <Card className="overflow-hidden">
      <CardHeader className="border-b border-border/60 bg-card/60">
        <div className="flex flex-col lg:flex-row lg:items-center justify-between gap-4">
          <div className="space-y-1">
            <div className="flex flex-wrap items-center gap-2.5">
              <ShieldCheck className="size-4 text-primary shrink-0" aria-hidden="true" />
              <CardTitle className="text-base">{t('compat.title')}</CardTitle>
              <Badge variant={statusBadgeVariant(report.overall_status)}>
                {t(`compat.status.${report.overall_status || 'offline'}`)}
              </Badge>
            </div>
            <CardDescription className="flex flex-wrap items-center gap-x-4 gap-y-1 font-mono text-xs">
              {report.host_environment && (
                <span>{t('compat.envLabel')}: {t(envKey)}</span>
              )}
              {typeof report.uid_non_root_count === 'number' && (
                <span>
                  {t('compat.idMapLabel')}: UID {report.uid_non_root_count.toLocaleString()} / GID {(report.gid_non_root_count || 0).toLocaleString()}
                </span>
              )}
            </CardDescription>
          </div>

          <div className="flex flex-wrap items-center gap-2">
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => compatQuery.refetch()}
              disabled={compatQuery.isFetching}
            >
              <RefreshCw className={`size-3.5 mr-1.5 ${compatQuery.isFetching ? 'animate-spin' : ''}`} aria-hidden="true" />
              {t('bench.refresh')}
            </Button>
            {canLaunch && (
              <Button
                type="button"
                size="sm"
                onClick={() => handleLaunchSafe(caps.safe_defaults?.template_preset || 'none')}
              >
                <Rocket className="size-3.5 mr-1.5" aria-hidden="true" />
                {t('compat.createSafeBtn')}
              </Button>
            )}
          </div>
        </div>
      </CardHeader>

      <CardContent className="pt-5 space-y-6">
        {report.overall_status === 'blocked' && (
          <div role="status" className="rounded-lg border border-destructive/40 bg-destructive/10 px-4 py-3 text-xs text-foreground flex items-start gap-2.5">
            <XCircle className="size-4 text-destructive shrink-0 mt-0.5" aria-hidden="true" />
            <span>{t('compat.blockedNotice')}</span>
          </div>
        )}
        {isOutdatedAgent && (
          <div role="status" className="rounded-lg border border-amber-500/40 bg-amber-500/10 px-4 py-3 text-xs text-foreground flex items-start gap-2.5">
            <AlertTriangle className="size-4 text-amber-500 shrink-0 mt-0.5" aria-hidden="true" />
            <span>{t('compat.outdatedNotice')}</span>
          </div>
        )}
        {report.overall_status === 'partial' && (
          <div role="status" className="rounded-lg border border-amber-500/40 bg-amber-500/10 px-4 py-3 text-xs text-foreground flex items-start gap-2.5">
            <AlertTriangle className="size-4 text-amber-500 shrink-0 mt-0.5" aria-hidden="true" />
            <span>{t('compat.partialNotice')}</span>
          </div>
        )}
        {report.overall_status === 'ready' && (
          <div role="status" className="rounded-lg border border-emerald-500/30 bg-emerald-500/10 px-4 py-3 text-xs text-foreground flex items-start gap-2.5">
            <ShieldCheck className="size-4 text-emerald-500 shrink-0 mt-0.5" aria-hidden="true" />
            <span>{t('compat.readyNotice')}</span>
          </div>
        )}

        {/* Host Capability Checks */}
        <div className="space-y-3">
          <h2 className="text-xs font-mono font-semibold text-muted-foreground">
            {t('compat.checksTitle')}
          </h2>
          <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
            {(report.checks || []).map((chk) => (
              <div key={chk.id} className="rounded-xl border border-border bg-background/60 p-3.5 space-y-1.5">
                <div className="flex items-center justify-between gap-2">
                  <span className="flex items-center gap-2 text-sm font-semibold text-foreground">
                    <CheckIcon status={chk.status} />
                    <span>{chk.label}</span>
                  </span>
                  <Badge variant={statusBadgeVariant(chk.status)}>{chk.status}</Badge>
                </div>
                <p className="text-xs text-muted-foreground leading-relaxed">{chk.detail}</p>
                {chk.remediation && (
                  <p className="text-xs text-foreground bg-muted/60 rounded-md px-2.5 py-1.5 font-mono leading-relaxed">
                    <span className="font-semibold">{t('compat.remediation')}:</span> {chk.remediation}
                  </p>
                )}
              </div>
            ))}
          </div>
        </div>

        {/* Safe Configurations & Templates */}
        {!isOutdatedAgent && (
        <div className="space-y-3 border-t border-border/60 pt-5">
          <div>
            <h2 className="text-xs font-mono font-semibold text-muted-foreground">
              {t('compat.safeProfileTitle')}
            </h2>
            <p className="text-xs text-muted-foreground mt-0.5">{t('compat.safeProfileDesc')}</p>
          </div>

          <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
            <div className="rounded-xl border border-border bg-background/60 p-4 space-y-2.5">
              <div className="text-xs font-semibold text-foreground flex items-center gap-2">
                <Cpu className="size-4 text-primary" aria-hidden="true" />
                <span>{t('compat.allowedTypes')}</span>
              </div>
              <div className="flex flex-wrap gap-2">
                <Badge variant={caps.can_create_container ? 'success' : 'destructive'}>
                  <Box className="size-3 mr-1" aria-hidden="true" />
                  {t('compat.typeContainer')}: {caps.can_create_container ? t('compat.typeSupported') : t('compat.typeUnsupported')}
                </Badge>
                <Badge variant={caps.can_create_vm ? 'success' : 'secondary'}>
                  {t('compat.typeVM')}: {caps.can_create_vm ? t('compat.typeSupported') : t('compat.typeUnsupported')}
                </Badge>
              </div>
            </div>

            <div className="rounded-xl border border-border bg-background/60 p-4 space-y-2.5">
              <div className="text-xs font-semibold text-foreground flex items-center gap-2">
                <ShieldCheck className="size-4 text-emerald-500" aria-hidden="true" />
                <span>{t('compat.safeTemplates')}</span>
              </div>
              {safeTemplates.length > 0 ? (
                <div className="flex flex-wrap gap-2">
                  {safeTemplates.map((tplId) => (
                    <Button
                      key={tplId}
                      type="button"
                      size="sm"
                      variant="outline"
                      onClick={() => handleLaunchSafe(tplId)}
                    >
                      <Rocket className="size-3.5 mr-1.5 text-primary" aria-hidden="true" />
                      {t(TEMPLATE_META[tplId]?.labelKey || tplId)}
                    </Button>
                  ))}
                </div>
              ) : (
                <p className="text-xs text-muted-foreground">{t('compat.blockedNotice')}</p>
              )}

              {Object.keys(blockedTemplates).length > 0 && (
                <div className="pt-2 border-t border-border/50 space-y-1">
                  <div className="text-[11px] font-medium text-muted-foreground flex items-center gap-1.5">
                    <Lock className="size-3" aria-hidden="true" />
                    <span>{t('compat.restrictedTemplates')}</span>
                  </div>
                  {Object.entries(blockedTemplates).map(([tplId, reason]) => (
                    <p key={tplId} className="text-[11px] text-muted-foreground">
                      <span className="font-mono font-semibold text-foreground">{t(TEMPLATE_META[tplId]?.labelKey || tplId)}:</span> {reason}
                    </p>
                  ))}
                </div>
              )}
            </div>
          </div>
        </div>
        )}
      </CardContent>
    </Card>
  );
}

export default NodeCompatibilityPanel;
