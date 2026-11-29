import { useEffect, useRef } from 'react';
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

export function SectionTabs({ id, label, sections, value, onChange }) {
  const list = useRef(null);

  useEffect(() => {
    const container = list.current;
    const selected = container?.querySelector('[aria-selected="true"]');
    if (!selected) return;
    const tab = selected.getBoundingClientRect();
    const viewport = container.getBoundingClientRect();
    if (tab.left < viewport.left) container.scrollBy({ left: tab.left - viewport.left });
    else if (tab.right > viewport.right) container.scrollBy({ left: tab.right - viewport.right });
  }, [value]);

  function handleKeyDown(event) {
    const tabs = Array.from(event.currentTarget.querySelectorAll('[role="tab"]'));
    const index = tabs.indexOf(event.target);
    if (index < 0) return;
    const direction = getComputedStyle(event.currentTarget).direction === 'rtl' ? -1 : 1;
    let next;
    switch (event.key) {
      case 'Home': next = 0; break;
      case 'End': next = tabs.length - 1; break;
      case 'ArrowLeft': next = (index - direction + tabs.length) % tabs.length; break;
      case 'ArrowRight': next = (index + direction + tabs.length) % tabs.length; break;
      default: return;
    }
    event.preventDefault();
    tabs[next].focus();
  }

  return (
    <div ref={list} role="tablist" aria-label={label} className="entity-section-tabs" onKeyDown={handleKeyDown}>
      {sections.map(([key, name, Icon]) => (
        <button key={key} id={`${id}-tab-${key}`} type="button" role="tab" tabIndex={key === value ? 0 : -1}
          aria-selected={key === value} onClick={() => onChange(key)}>
          <Icon aria-hidden="true" />
          <span>{name}</span>
        </button>
      ))}
    </div>
  );
}

export function SectionTabPanel({ id, section, active, children }) {
  return <div hidden={!active} role="tabpanel" aria-labelledby={`${id}-tab-${section}`} tabIndex={active ? 0 : undefined}>
    {children}
  </div>;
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
