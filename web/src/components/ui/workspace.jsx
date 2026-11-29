import { useRef } from 'react';
import { Link } from '@tanstack/react-router';
import { ArrowLeft, ChevronDown, Ellipsis, Loader2 } from 'lucide-react';
import { DropdownMenu, DropdownMenuContent, DropdownMenuTrigger } from './dropdown-menu';
import { Button, Card } from './primitives';

export function EntityBackLink({ to, params, children }) {
  return <Link to={to} params={params} className="entity-back-link">
    <ArrowLeft aria-hidden="true" /><span>{children}</span>
  </Link>;
}

export function EntityMenu({ label, children, loading = false, onOpen }) {
  const trigger = useRef(null);
  return <DropdownMenu onOpenChange={open => { if (open) onOpen?.(trigger.current); }}>
    <DropdownMenuTrigger asChild>
      <Button ref={trigger} type="button" variant="ghost" size="icon" className="entity-edit entity-menu-trigger" aria-label={label} aria-busy={loading}>
        {loading ? <Loader2 className="size-4 animate-spin" aria-hidden="true" /> : <Ellipsis className="size-4" aria-hidden="true" />}
      </Button>
    </DropdownMenuTrigger>
    <DropdownMenuContent align="end">{children}</DropdownMenuContent>
  </DropdownMenu>;
}

export function SectionNavigation({ label, sections, value, onChange }) {
  return (
    <nav className="workspace-sections" aria-label={label}>
      {sections.map(([id, name, Icon]) => (
        <button key={id} type="button" aria-pressed={id === value} onClick={() => onChange(id)}>
          <Icon aria-hidden="true" />
          <span>{name}</span>
        </button>
      ))}
    </nav>
  );
}

export function Disclosure({ label, children }) {
  return <details className="workspace-disclosure">
    <summary><span>{label}</span><ChevronDown aria-hidden="true" /></summary>
    <div className="workspace-disclosure-content">{children}</div>
  </details>;
}

export function FactPanel({ title, facts, children }) {
  return (
    <Card className="workspace-facts">
      <h2>{title}</h2>
      <dl>{facts.map(([label, value]) => (
        <div key={label}><dt>{label}</dt><dd>{value ?? '—'}</dd></div>
      ))}</dl>
      {children}
    </Card>
  );
}
