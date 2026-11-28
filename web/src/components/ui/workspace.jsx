import { Card } from './primitives';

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
