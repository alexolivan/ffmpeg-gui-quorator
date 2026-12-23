import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { SUPPORTED_LANGUAGES, type SupportedLanguage } from '../i18n';
import type { StatusResponse } from '../types/quorator';
import { ThemedSelect } from './ThemedSelect';

export type NavTab = 'quorum' | 'keys' | 'settings';

interface HeaderBarProps {
  status: StatusResponse;
  activeTab: NavTab;
  onSelectTab: (tab: NavTab) => void;
  onToggleListener: () => void;
  busyListener: boolean;
}

function formatUptime(sec: number): string {
  if (sec <= 0) return '0s';
  const h = Math.floor(sec / 3600);
  const m = Math.floor((sec % 3600) / 60);
  const s = sec % 60;
  if (h > 0) return `${h}h ${m}m`;
  if (m > 0) return `${m}m ${s}s`;
  return `${s}s`;
}

export function HeaderBar({
  status,
  activeTab,
  onSelectTab,
  onToggleListener,
  busyListener,
}: HeaderBarProps) {
  const { t, i18n } = useTranslation();
  const [copiedUuid, setCopiedUuid] = useState(false);

  const handleCopyUuid = async () => {
    try {
      await navigator.clipboard.writeText(status.node_id);
      setCopiedUuid(true);
      setTimeout(() => setCopiedUuid(false), 1500);
    } catch {
      // Clipboard may be unavailable in restricted environments.
    }
  };

  return (
    <header className="glass-card shrink-0 px-4 py-3 mb-3 flex flex-col gap-2.5">
      <div className="flex items-center justify-between gap-3 min-w-0">
        <div className="min-w-0 flex flex-col gap-0.5">
          <div className="flex items-center gap-2 min-w-0">
            <h1 className="text-base font-bold tracking-tight truncate max-w-[200px]" title={status.name}>
              {status.name}
            </h1>
            <span className="shrink-0 text-[10px] font-mono px-1.5 py-0.5 rounded-full border border-brand-blue/30 bg-brand-blue/10 text-brand-blue">
              v{status.version}
            </span>
            <span className="shrink-0 text-[10px] font-mono px-1.5 py-0.5 rounded-full border border-[var(--glass-border)] text-[var(--text-secondary)]">
              voter_only
            </span>
          </div>
          <div className="flex items-center gap-1.5 text-[11px] text-[var(--text-secondary)] min-w-0">
            <span className="shrink-0">{t('header.uuid')}:</span>
            <code className="font-mono truncate max-w-[235px] select-text" title={status.node_id}>
              {status.node_id}
            </code>
            <button
              type="button"
              onClick={handleCopyUuid}
              className="shrink-0 px-1.5 py-0 text-[10px] rounded border border-[var(--glass-border)] hover:border-brand-lime/50 text-[var(--text-primary)] cursor-pointer"
            >
              {copiedUuid ? t('app.copied') : t('app.copy')}
            </button>
          </div>
        </div>

        <div className="flex items-center gap-2 shrink-0">
          <div
            className={`px-2.5 py-1 rounded-full border text-[11px] font-mono flex items-center gap-1.5 whitespace-nowrap ${
              status.running
                ? 'border-brand-lime/40 bg-brand-lime/10 text-brand-lime'
                : 'border-brand-orange/40 bg-brand-orange/10 text-brand-orange'
            }`}
          >
            <span
              className={`w-1.5 h-1.5 rounded-full shrink-0 ${
                status.running ? 'bg-brand-lime' : 'bg-brand-orange'
              }`}
            />
            <span>
              {status.running
                ? `${t('header.listening')} ${status.scheme}://${status.listen_addr}`
                : t('header.stopped')}
            </span>
          </div>

          {status.running && status.beacon_enabled && (
            <span
              className="text-[11px] font-mono px-2 py-1 rounded-full border border-brand-lime/40 bg-brand-lime/10 text-brand-lime whitespace-nowrap"
              title={status.local_ips?.join(', ') || ''}
            >
              {t('header.beaconBadge', { port: status.beacon_port })}
            </span>
          )}

          <button
            type="button"
            disabled={busyListener}
            onClick={onToggleListener}
            className={`px-2.5 py-1 rounded-lg border text-[11px] font-semibold cursor-pointer disabled:opacity-50 whitespace-nowrap ${
              status.running
                ? 'border-brand-orange/40 bg-brand-orange/10 text-brand-orange hover:border-brand-orange'
                : 'border-brand-lime/40 bg-brand-lime/10 text-brand-lime hover:border-brand-lime'
            }`}
          >
            {status.running ? t('header.stop') : t('header.start')}
          </button>

          <ThemedSelect
            ariaLabel={t('settings.language')}
            value={i18n.language as SupportedLanguage}
            onChange={(nextLang) => void i18n.changeLanguage(nextLang)}
            mono
            className="min-w-[64px]"
            buttonClassName="px-2 py-1 text-[11px] uppercase"
            options={SUPPORTED_LANGUAGES.map((lang) => ({
              value: lang,
              label: lang.toUpperCase(),
            }))}
          />
        </div>
      </div>

      <nav className="flex items-center justify-between gap-2 border-t border-[var(--glass-border)] pt-2">
        <div className="flex items-center gap-1.5">
          {(['quorum', 'keys', 'settings'] as NavTab[]).map((tab) => {
            const active = activeTab === tab;
            return (
              <button
                key={tab}
                type="button"
                onClick={() => onSelectTab(tab)}
                className={`px-3 py-1 rounded-lg text-xs font-semibold transition-colors cursor-pointer border whitespace-nowrap ${
                  active
                    ? 'border-brand-lime/40 bg-brand-lime/15 text-brand-lime'
                    : 'border-transparent text-[var(--text-secondary)] hover:text-[var(--text-primary)] hover:border-[var(--glass-border)]'
                }`}
              >
                {t(`nav.${tab}`)}
              </button>
            );
          })}
        </div>

        <div className="flex items-center gap-2 text-[11px] font-mono text-[var(--text-secondary)] whitespace-nowrap">
          {status.local_ips && status.local_ips.length > 0 && (
            <span
              className="px-2 py-0.5 rounded-full border border-[var(--glass-border)] select-text"
              title={status.local_ips.join(', ')}
            >
              {status.local_ips[0]}
            </span>
          )}
          {status.running && (
            <span className="opacity-85">
              {t('header.uptime')}: {formatUptime(status.uptime_seconds)}
            </span>
          )}
        </div>
      </nav>
    </header>
  );
}
