import { useTranslation } from 'react-i18next';
import type { LeaseSnapshot, VoterEvent } from '../types/quorator';

interface LiveQuorumViewProps {
  leases: LeaseSnapshot[];
  events: VoterEvent[];
  onReleaseLease: (triggerKey: string) => void;
}

function formatEventTime(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  return d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit' });
}

export function LiveQuorumView({ leases, events, onReleaseLease }: LiveQuorumViewProps) {
  const { t } = useTranslation();

  const handleReleaseClick = (triggerKey: string) => {
    if (window.confirm(t('quorum.releaseConfirm', { trigger: triggerKey }))) {
      onReleaseLease(triggerKey);
    }
  };

  return (
    <div className="flex-1 min-h-0 flex flex-col gap-3">
      <section className="glass-card shrink-0 p-4 select-text">
        <h2 className="text-sm font-semibold mb-2.5">{t('quorum.activeLeasesTitle')}</h2>
        {leases.length === 0 ? (
          <p className="text-xs text-[var(--text-secondary)] py-6 text-center">
            {t('quorum.emptyLeases')}
          </p>
        ) : (
          <div className="grid grid-cols-1 md:grid-cols-2 gap-3 max-h-56 overflow-y-auto pr-1">
            {leases.map((lease) => {
              const pct =
                lease.ttl_seconds > 0
                  ? Math.max(0, Math.min(100, (lease.lease_remaining_seconds / lease.ttl_seconds) * 100))
                  : 0;
              const locked = lease.lease_remaining_seconds > 0;
              return (
                <div
                  key={lease.trigger_key}
                  className="p-3 rounded-xl border border-[var(--glass-border)] bg-[var(--input-bg)] flex flex-col gap-1.5"
                >
                  <div className="flex items-center justify-between gap-2">
                    <div className="min-w-0">
                      <span className="text-xs text-[var(--text-secondary)]">{t('quorum.trigger')}: </span>
                      <span className="font-mono font-semibold text-sm truncate" title={lease.trigger_key}>
                        {lease.trigger_key}
                      </span>
                    </div>
                    <div className="flex items-center gap-1.5 shrink-0">
                      <span
                        className={`text-[10px] font-mono px-2 py-0.5 rounded-full border ${
                          locked
                            ? 'border-brand-lime/40 bg-brand-lime/10 text-brand-lime'
                            : 'border-brand-orange/40 bg-brand-orange/10 text-brand-orange'
                        }`}
                      >
                        {locked ? t('quorum.locked') : t('quorum.expired')}
                      </span>
                      <button
                        type="button"
                        onClick={() => handleReleaseClick(lease.trigger_key)}
                        className="px-2 py-0.5 rounded border border-brand-orange/40 text-brand-orange text-[10px] hover:bg-brand-orange/10 cursor-pointer"
                      >
                        {t('quorum.release')}
                      </button>
                    </div>
                  </div>

                  <div className="text-xs grid grid-cols-3 gap-2 font-mono">
                    <div className="col-span-2 truncate" title={lease.leader_node_id}>
                      <span className="text-[var(--text-secondary)]">{t('quorum.leader')}: </span>
                      <span>{lease.leader_node_id}</span>
                    </div>
                    <div className="text-right">
                      <span className="text-[var(--text-secondary)]">{t('quorum.weight')}: </span>
                      <span>{lease.leader_weight}</span>
                    </div>
                  </div>

                  <div className="flex items-center justify-between text-[11px] font-mono text-[var(--text-secondary)]">
                    <span>{t('quorum.epoch')}: {lease.epoch}</span>
                    <span>
                      {t('quorum.ttlRemaining')}: {lease.lease_remaining_seconds.toFixed(1)}s / {lease.ttl_seconds.toFixed(0)}s
                    </span>
                  </div>

                  <div className="w-full h-1.5 rounded-full overflow-hidden bg-[var(--track-bg)]">
                    <div
                      className="h-full transition-all duration-300 bg-brand-lime"
                      style={{ width: `${pct}%` }}
                    />
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </section>

      <section className="glass-card flex-1 min-h-0 p-4 flex flex-col select-text">
        <h2 className="text-sm font-semibold shrink-0 mb-2.5">{t('quorum.eventsTitle')}</h2>
        {events.length === 0 ? (
          <div className="flex-1 flex items-center justify-center">
            <p className="text-xs text-[var(--text-secondary)] text-center">
              {t('quorum.emptyEvents')}
            </p>
          </div>
        ) : (
          <div className="flex-1 min-h-0 overflow-y-auto overflow-x-hidden pr-1">
            <table className="w-full table-fixed text-left border-collapse text-xs">
              <thead className="sticky top-0 bg-[var(--select-bg)] z-10">
                <tr className="border-b border-[var(--glass-border)] text-[var(--text-secondary)] uppercase text-[10px]">
                  <th className="py-1.5 pr-3 w-24">{t('quorum.colTimestamp')}</th>
                  <th className="py-1.5 pr-3 w-44">{t('quorum.colEvent')}</th>
                  <th className="py-1.5 pr-3 w-[22%]">{t('quorum.colTrigger')}</th>
                  <th className="py-1.5 pr-3">{t('quorum.colNode')}</th>
                  <th className="py-1.5 text-right w-16">{t('quorum.colEpoch')}</th>
                </tr>
              </thead>
              <tbody className="font-mono">
                {events.map((ev, idx) => (
                  <tr key={`${ev.timestamp}-${idx}`} className="border-b border-[var(--glass-border)]/50">
                    <td
                      className="py-1.5 pr-3 whitespace-nowrap text-[var(--text-secondary)]"
                      title={ev.timestamp}
                    >
                      {formatEventTime(ev.timestamp)}
                    </td>
                    <td className="py-1.5 pr-3 text-brand-blue truncate" title={ev.event}>
                      {ev.event}
                    </td>
                    <td className="py-1.5 pr-3 truncate" title={ev.trigger_key}>
                      {ev.trigger_key}
                    </td>
                    <td className="py-1.5 pr-3 truncate" title={ev.node_id || '-'}>
                      {ev.node_id || '-'}
                    </td>
                    <td className="py-1.5 text-right">{ev.epoch}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>
    </div>
  );
}
