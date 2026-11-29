import { Link } from '@tanstack/react-router';
import { ArrowLeft, ChevronRight } from 'lucide-react';
import { Card } from './primitives';

export function EntityBreadcrumb({ label, parents, current }) {
  return (
    <nav className="entity-breadcrumb" aria-label={label}>
      <ol>
        {parents.map(({ name, to, params }) => (
          <li key={to}>
            <Link to={to} params={params} title={name}>
              <ArrowLeft className="entity-breadcrumb-back" aria-hidden="true" />
              <span>{name}</span>
            </Link>
            <ChevronRight className="entity-breadcrumb-divider" aria-hidden="true" />
          </li>
        ))}
        <li className="entity-breadcrumb-current" aria-current="page" title={current}><span>{current}</span></li>
      </ol>
    </nav>
  );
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
