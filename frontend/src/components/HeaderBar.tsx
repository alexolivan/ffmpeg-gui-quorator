import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { SUPPORTED_LANGUAGES, type SupportedLanguage } from '../i18n';
import type { StatusResponse } from '../types/quorator';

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
    <header className="glass-card p-4 mb-4 flex flex-col gap-3">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="min-w-0">
          <div className="flex items-center gap-2.5 flex-wrap">
            <h1 className="text-lg font-bold tracking-tight truncate max-w-[260px]" title={status.name}>
              {status.name}
            </h1>
            <span className="text-[11px] font-mono px-2 py-0.5 rounded-full border border-brand-blue/30 bg-brand-blue/10 text-brand-blue">
              v{status.version}
            </span>
            <span className="text-[11px] font-mono px-2 py-0.5 rounded-full border border-[var(--glass-border)] text-[var(--text-secondary)]">
              {t('app.subtitle')}
            </span>
            {status.running && status.beacon_enabled && (
              <span
                className="text-[11px] font-mono px-2 py-0.5 rounded-full border border-brand-lime/40 bg-brand-lime/10 text-brand-lime"
                title={status.local_ips?.join(', ') || ''}
              >
                {t('header.beaconBadge', { port: status.beacon_port })}
              </span>
            )}
            {status.local_ips && status.local_ips.length > 0 && (
              <span className="text-[11px] font-mono px-2 py-0.5 rounded-full border border-[var(--glass-border)] text-[var(--text-secondary)] select-text">
                {status.local_ips[0]}
              </span>
            )}
          </div>
          <div className="flex items-center gap-2 mt-1 text-xs text-[var(--text-secondary)]">
            <span>{t('header.uuid')}:</span>
            <code className="font-mono truncate max-w-[260px]" title={status.node_id}>
              {status.node_id}
            </code>
            <button
              type="button"
              onClick={handleCopyUuid}
              className="px-2 py-0.5 text-[11px] rounded border border-[var(--glass-border)] hover:border-brand-lime/50 text-[var(--text-primary)] cursor-pointer"
            >
              {copiedUuid ? t('app.copied') : t('app.copy')}
            </button>
          </div>
        </div>

        <div className="flex items-center gap-2.5 flex-wrap">
          <div
            className={`px-3 py-1.5 rounded-full border text-xs font-mono flex items-center gap-2 ${
              status.running
                ? 'border-brand-lime/40 bg-brand-lime/10 text-brand-lime'
                : 'border-brand-orange/40 bg-brand-orange/10 text-brand-orange'
            }`}
          >
            <span
              className={`w-2 h-2 rounded-full ${
                status.running ? 'bg-brand-lime' : 'bg-brand-orange'
              }`}
            />
            <span>
              {status.running
                ? `${t('header.listening')} ${status.scheme}://${status.listen_addr}`
                : t('header.stopped')}
            </span>
            {status.running && (
              <span className="opacity-80">· {t('header.uptime')}: {formatUptime(status.uptime_seconds)}</span>
            )}
          </div>

          <button
            type="button"
            disabled={busyListener}
            onClick={onToggleListener}
            className={`px-3 py-1.5 rounded-lg border text-xs font-semibold cursor-pointer disabled:opacity-50 ${
              status.running
                ? 'border-brand-orange/40 bg-brand-orange/10 text-brand-orange hover:border-brand-orange'
                : 'border-brand-lime/40 bg-brand-lime/10 text-brand-lime hover:border-brand-lime'
            }`}
          >
            {status.running ? t('header.stop') : t('header.start')}
          </button>

          <select
            aria-label={t('settings.language')}
            value={i18n.language as SupportedLanguage}
            onChange={(e) => i18n.changeLanguage(e.target.value)}
            className="px-2 py-1.5 rounded-lg border text-xs font-mono uppercase cursor-pointer"
          >
            {SUPPORTED_LANGUAGES.map((lang) => (
              <option key={lang} value={lang}>
                {lang.toUpperCase()}
              </option>
            ))}
          </select>
        </div>
      </div>

      <nav className="flex items-center gap-2 border-t border-[var(--glass-border)] pt-3">
        {(['quorum', 'keys', 'settings'] as NavTab[]).map((tab) => {
          const active = activeTab === tab;
          return (
            <button
              key={tab}
              type="button"
              onClick={() => onSelectTab(tab)}
              className={`px-3.5 py-1.5 rounded-lg text-xs font-semibold transition-colors cursor-pointer border ${
                active
                  ? 'border-brand-lime/40 bg-brand-lime/15 text-brand-lime'
                  : 'border-transparent text-[var(--text-secondary)] hover:text-[var(--text-primary)] hover:border-[var(--glass-border)]'
              }`}
            >
              {t(`nav.${tab}`)}
            </button>
          );
        })}
      </nav>
    </header>
  );
}
