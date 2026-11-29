import { Button, Card } from './primitives';
import { useI18n } from '../../i18n';

export function Skeleton({ className = '' }) {
  return <span aria-hidden="true" className={`block rounded-md bg-muted motion-safe:animate-pulse ${className}`} />;
}

export function LoadingRegion({ children, className }) {
  const { t } = useI18n();
  return <div className={className} role="status" aria-busy="true" data-loading-skeleton>
    <span className="sr-only">{t('common.loading')}</span>
    {children}
  </div>;
}

export function DataError({ retry }) {
  const { t } = useI18n();
  return <Card className="workspace-panel">
    <p role="alert">{t('console.loadError')}</p>
    <Button type="button" variant="outline" className="self-start" onClick={() => retry()}>{t('console.retry')}</Button>
  </Card>;
}

export function SkeletonRows({ count = 3, audit = false }) {
  return <LoadingRegion className="grid gap-2">
    {Array.from({ length: count }, (_, index) => (
      <div key={index} className={`grid grid-cols-3 items-center gap-4 border-b border-border px-4 py-3 ${audit ? 'sm:grid-cols-4' : ''}`}>
        <Skeleton className="h-4 w-4/5" /><Skeleton className="h-4 w-3/4" /><Skeleton className="h-4 w-full" />
        {audit && <Skeleton className="hidden h-4 w-4/5 sm:block" />}
      </div>
    ))}
  </LoadingRegion>;
}

export function FormSkeleton({ fields = 3 }) {
  return <LoadingRegion className="grid gap-4">
    {Array.from({ length: fields }, (_, index) => (
      <div key={index} className="grid gap-2"><Skeleton className="h-3 w-28" /><Skeleton className="h-10 w-full" /></div>
    ))}
  </LoadingRegion>;
}

export function PageSkeleton({ kind, view = 'list' }) {
  const entity = kind === 'instance' || kind === 'node';
  const heading = <div className="grid gap-2"><Skeleton className="h-8 w-2/3 max-w-xs" /><Skeleton className="h-4 w-full max-w-md" /></div>;
  const rows = <Card><SkeletonRows audit={kind === 'logs'} /></Card>;
  const search = <Card className="flex justify-between gap-4 p-3"><Skeleton className="h-6 w-28" /><Skeleton className="h-9 w-2/5" /></Card>;
  const fields = <Card className="workspace-panel"><FormSkeleton /></Card>;
  const tabs = <Card className="grid grid-cols-2 gap-2 p-2 sm:grid-cols-4">{[0, 1, 2, 3].map(i => <Skeleton key={i} className="h-10" />)}</Card>;

  return <LoadingRegion className={kind === 'auth' ? 'console-page w-full max-w-md' : 'console-page'}>
    {kind === 'overview' ? <Card className="workspace-panel min-h-52 justify-center">{heading}<Skeleton className="h-10 w-36" /></Card>
      : entity ? <>
        <Skeleton className="h-11 w-36" />
        <div className="refine-entity-header">
          <div className="entity-rename w-full">
            <Skeleton className="h-8 w-1/2 max-w-xs" /><Skeleton className="size-11 shrink-0" />
          </div>
        </div>
      </> : heading}
    {kind === 'overview' && <>
      <div className="console-metric-grid">{[0, 1, 2].map(i => <Card key={i} className="p-4"><Skeleton className="h-16" /></Card>)}</div>
      <div className="workspace-layout">{rows}{fields}</div>
    </>}
    {kind === 'nodes' && <>
      <Card className="flex justify-between gap-4 p-3"><Skeleton className="h-10 w-1/2" /><Skeleton className="h-10 w-24" /></Card>
      <div className="workspace-node-list" data-view={view}>{[0, 1, 2].map(i => <Card key={i} className={`grid items-center gap-3 p-4 ${view === 'grid' ? 'min-h-32 grid-cols-2' : 'min-h-20 grid-cols-2 lg:grid-cols-4'}`}>
        <div className="flex items-center gap-2"><Skeleton className="size-8 shrink-0" /><Skeleton className="h-4 w-full" /></div>
        <Skeleton className="h-4 w-3/4" /><Skeleton className="h-4 w-16" /><Skeleton className="h-4 w-12" />
      </Card>)}</div>
    </>}
    {kind === 'node' && <div className="workspace-content"><Card className="overflow-hidden">
      {search}<SkeletonRows />
    </Card></div>}
    {kind === 'instance' && <Card className="workspace-panel"><Skeleton className="h-6 w-1/2 max-w-60" />
      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">{[0, 1, 2, 3].map(i => <Skeleton key={i} className="h-40" />)}</div>
    </Card>}
    {kind === 'monitoring' && <Card className="workspace-panel"><Skeleton className="h-6 w-1/2" /><div className="workspace-monitor-charts">{[0, 1, 2].map(i => <Skeleton key={i} className="h-32" />)}</div></Card>}
    {kind === 'logs' && <>{search}{rows}</>}
    {(kind === 'settings' || kind === 'keys' || kind === 'profile') && <>
      {kind !== 'profile' && tabs}
      <div className="workspace-layout">{kind === 'keys' ? rows : fields}{fields}</div>
    </>}
    {kind === 'auth' && fields}
  </LoadingRegion>;
}
