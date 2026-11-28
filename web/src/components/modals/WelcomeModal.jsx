import { useEffect, useRef } from 'react';
import { ArrowRight, Camera, Cpu, KeyRound, Layers3, ShieldCheck } from 'lucide-react';
import { Button, Card } from '../ui/primitives';
import { useI18n } from '../../i18n';
import { useFocusTrap } from '../../utils/useFocusTrap';

const topics = [
  [ShieldCheck, 'security'],
  [Cpu, 'resource'],
  [KeyRound, 'ssh'],
  [Camera, 'snapshot'],
];

export function WelcomeModal({ onClose }) {
  const { t } = useI18n();
  const dialog = useRef(null);
  useFocusTrap(dialog, true);

  const dismiss = () => {
    localStorage.setItem('space_lxd_welcome_seen', 'true');
    onClose();
  };

  useEffect(() => {
    const handleKey = (event) => { if (event.key === 'Escape') dismiss(); };
    document.addEventListener('keydown', handleKey);
    return () => document.removeEventListener('keydown', handleKey);
  }, [onClose]);

  return (
    <div className="fixed inset-0 z-50 console-modal-scrim flex items-center justify-center p-4">
      <section ref={dialog} role="dialog" aria-modal="true" aria-labelledby="welcome-title" className="w-full max-w-xl">
        <Card className="console-dialog flex flex-col gap-5 p-5 sm:p-7">
          <div className="flex items-start gap-4">
            <span className="console-mark"><Layers3 aria-hidden="true" /></span>
            <div className="flex flex-col gap-2">
              <h2 id="welcome-title" className="text-xl font-bold tracking-tight">{t('welcome.title')}</h2>
              <p className="text-sm text-muted-foreground">{t('welcome.subtitle')}</p>
            </div>
          </div>
          <ul className="grid gap-3 sm:grid-cols-2">
            {topics.map(([Icon, key]) => (
              <li key={key} className="flex items-start gap-3 rounded-lg border border-border p-3">
                <Icon className="mt-0.5 size-4 shrink-0 text-primary" aria-hidden="true" />
                <div className="flex flex-col gap-1">
                  <strong className="text-sm">{t(`welcome.${key}`)}</strong>
                  <p className="text-xs leading-relaxed text-muted-foreground">{t(`welcome.${key}Desc`)}</p>
                </div>
              </li>
            ))}
          </ul>
          <div className="flex flex-wrap items-center justify-between gap-3">
            <a href="https://github.com/rizkykr/space-lxd" target="_blank" rel="noopener noreferrer" className="text-sm text-primary hover:underline">{t('welcome.github')}</a>
            <Button onClick={dismiss}>{t('welcome.start')}<ArrowRight data-icon="inline-end" aria-hidden="true" /></Button>
          </div>
        </Card>
      </section>
    </div>
  );
}

export default WelcomeModal;
