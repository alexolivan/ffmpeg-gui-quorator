import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import type { GenerateTokenResult, TokenView } from '../types/quorator';
import { GenerateTokenModal } from './GenerateTokenModal';

interface WitnessKeysViewProps {
  tokens: TokenView[];
  contenderErrors: Record<string, string>;
  suggestedEndpoints: string[];
  onGenerateToken: (alias: string, endpoint: string) => Promise<GenerateTokenResult>;
  onSetStatus: (tokenID: string, status: string) => Promise<void>;
  onDeleteToken: (tokenID: string) => Promise<void>;
}

const LIVE_THRESHOLD_MS = 45_000;

function isPeerLive(iso?: string): boolean | null {
  if (!iso) return null;
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return null;
  return Date.now() - d.getTime() <= LIVE_THRESHOLD_MS;
}

function formatShortTimestamp(iso?: string): string {
  if (!iso) return '-';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  return d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit' });
}

export function WitnessKeysView({
  tokens,
  contenderErrors,
  suggestedEndpoints,
  onGenerateToken,
  onSetStatus,
  onDeleteToken,
}: WitnessKeysViewProps) {
  const { t } = useTranslation();
  const [modalOpen, setModalOpen] = useState(false);

  const nodeStatusBadge = (tok: TokenView) => {
    const live = isPeerLive(tok.last_used_at);
    const announceErr = tok.last_peer_ip ? contenderErrors[tok.last_peer_ip] : undefined;

    if (live === true) {
      return {
        label: t('keys.nodeOnline'),
        cls: 'border-brand-lime/40 bg-brand-lime/10 text-brand-lime',
        title: announceErr
          ? `${t('keys.peerOnline')} — ${t('keys.unreachableTooltip', { ip: tok.last_peer_ip, error: announceErr })}`
          : t('keys.peerOnline'),
      };
    }
    if (announceErr) {
      return {
        label: t('keys.nodeUnreachable'),
        cls: 'border-brand-orange/50 bg-brand-orange/15 text-brand-orange',
        title: t('keys.unreachableTooltip', { ip: tok.last_peer_ip, error: announceErr }),
      };
    }
    if (live === false) {
      return {
        label: t('keys.nodeOffline'),
        cls: 'border-brand-orange/40 bg-brand-orange/10 text-brand-orange',
        title: t('keys.peerOffline'),
      };
    }
    return {
      label: t('keys.nodeWaiting'),
      cls: 'border-[var(--glass-border)] text-[var(--text-secondary)]',
      title: t('keys.peerWaiting'),
    };
  };

  const keyStatusBadge = (status: string) => {
    switch (status) {
      case 'active':
        return {
          label: t('keys.statusActive'),
          cls: 'border-[var(--glass-border)] bg-[var(--input-bg)] text-[var(--text-primary)]',
        };
      case 'suspended':
        return {
          label: t('keys.statusSuspended'),
          cls: 'border-brand-orange/40 bg-brand-orange/10 text-brand-orange',
        };
      default:
        return {
          label: t('keys.statusRevoked'),
          cls: 'border-[var(--glass-border)] text-[var(--text-secondary)] opacity-70',
        };
    }
  };

  const handleDelete = (tok: TokenView) => {
    if (window.confirm(t('keys.deleteConfirm', { alias: tok.alias, tokenId: tok.token_id }))) {
      void onDeleteToken(tok.token_id);
    }
  };

  return (
    <>
      <section className="glass-card p-4 flex-1 min-h-0 flex flex-col gap-3">
        <div className="shrink-0 flex items-center justify-between gap-3">
          <h2 className="text-sm font-semibold">{t('keys.title')}</h2>
          <button
            type="button"
            onClick={() => setModalOpen(true)}
            className="px-3.5 py-1.5 rounded-lg border border-brand-lime/40 bg-brand-lime/15 text-brand-lime text-xs font-semibold cursor-pointer hover:border-brand-lime whitespace-nowrap"
          >
            {t('keys.generateBtn')}
          </button>
        </div>

        {tokens.length === 0 ? (
          <div className="flex-1 flex items-center justify-center">
            <p className="text-xs text-[var(--text-secondary)] text-center">
              {t('keys.emptyKeys')}
            </p>
          </div>
        ) : (
          <div className="flex-1 min-h-0 overflow-y-auto overflow-x-hidden select-text pr-1">
            <table className="w-full table-fixed text-left border-collapse text-xs select-text">
              <thead className="sticky top-0 bg-[var(--select-bg)] z-10">
                <tr className="border-b border-[var(--glass-border)] text-[var(--text-secondary)] uppercase text-[10px]">
                  <th className="py-2 pr-3 w-[22%]">
                    {t('keys.alias')} / {t('keys.tokenId')}
                  </th>
                  <th className="py-2 pr-3 w-[108px]">{t('keys.nodeStatus')}</th>
                  <th className="py-2 pr-3 w-[22%]">
                    {t('keys.lastPeerIp')} / {t('keys.lastCandidate')}
                  </th>
                  <th className="py-2 pr-3 w-24">{t('keys.lastUsed')}</th>
                  <th className="py-2 pr-3 w-[108px]">{t('keys.keyStatus')}</th>
                  <th className="py-2 text-right w-48">{t('keys.keyActions')}</th>
                </tr>
              </thead>
              <tbody>
                {tokens.map((tok) => {
                  const nodeBadge = nodeStatusBadge(tok);
                  const keyBadge = keyStatusBadge(tok.status);
                  return (
                    <tr key={tok.token_id} className="border-b border-[var(--glass-border)]/50 align-middle">
                      <td className="py-2.5 pr-3">
                        <div className="font-semibold truncate" title={tok.alias}>
                          {tok.alias}
                        </div>
                        <div className="mt-0.5 font-mono text-[11px] text-[var(--text-secondary)] truncate" title={tok.token_id}>
                          {tok.token_id}
                        </div>
                      </td>
                      <td className="py-2.5 pr-3">
                        <span
                          className={`inline-block text-[10px] font-mono px-2 py-0.5 rounded-full border whitespace-nowrap ${nodeBadge.cls}`}
                          title={nodeBadge.title}
                        >
                          {nodeBadge.label}
                        </span>
                      </td>
                      <td className="py-2.5 pr-3 font-mono">
                        <div className="truncate" title={tok.last_peer_ip || '-'}>
                          {tok.last_peer_ip || '-'}
                        </div>
                        <div className="text-[11px] text-[var(--text-secondary)] truncate" title={tok.last_candidate_id || '-'}>
                          {tok.last_candidate_id || '-'}
                        </div>
                      </td>
                      <td
                        className="py-2.5 pr-3 font-mono text-[11px] text-[var(--text-secondary)] whitespace-nowrap"
                        title={tok.last_used_at || '-'}
                      >
                        {formatShortTimestamp(tok.last_used_at)}
                      </td>
                      <td className="py-2.5 pr-3">
                        <div className="flex flex-col items-start gap-1">
                          <span className={`inline-block text-[10px] font-mono px-2 py-0.5 rounded-full border whitespace-nowrap ${keyBadge.cls}`}>
                            {keyBadge.label}
                          </span>
                          {tok.shared_peers && tok.shared_peers.length >= 2 && (
                            <span
                              className="inline-block text-[10px] font-mono px-2 py-0.5 rounded-full border border-brand-orange/50 bg-brand-orange/15 text-brand-orange whitespace-nowrap"
                              title={t('keys.sharedTooltip', { peers: tok.shared_peers.join(', ') })}
                            >
                              {t('keys.sharedBadge', { count: tok.shared_peers.length })}
                            </span>
                          )}
                        </div>
                      </td>
                      <td className="py-2.5 text-right whitespace-nowrap">
                        <div className="inline-flex items-center gap-1">
                          {tok.status === 'active' ? (
                            <button
                              type="button"
                              onClick={() => void onSetStatus(tok.token_id, 'suspended')}
                              className="px-2 py-1 rounded border border-brand-orange/40 text-brand-orange text-[10px] cursor-pointer hover:bg-brand-orange/10"
                            >
                              {t('keys.suspend')}
                            </button>
                          ) : tok.status === 'suspended' ? (
                            <button
                              type="button"
                              onClick={() => void onSetStatus(tok.token_id, 'active')}
                              className="px-2 py-1 rounded border border-brand-lime/40 text-brand-lime text-[10px] cursor-pointer hover:bg-brand-lime/10"
                            >
                              {t('keys.activate')}
                            </button>
                          ) : null}
                          {tok.status !== 'revoked' && (
                            <button
                              type="button"
                              onClick={() => void onSetStatus(tok.token_id, 'revoked')}
                              className="px-2 py-1 rounded border border-[var(--glass-border)] text-[var(--text-secondary)] text-[10px] cursor-pointer hover:text-[var(--text-primary)]"
                            >
                              {t('keys.revoke')}
                            </button>
                          )}
                          <button
                            type="button"
                            onClick={() => handleDelete(tok)}
                            className="px-2 py-1 rounded border border-[var(--glass-border)] text-[var(--text-secondary)] hover:text-brand-orange text-[10px] cursor-pointer"
                          >
                            {t('keys.delete')}
                          </button>
                        </div>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
      </section>

      <GenerateTokenModal
        open={modalOpen}
        suggestedEndpoints={suggestedEndpoints}
        onClose={() => setModalOpen(false)}
        onGenerate={onGenerateToken}
      />
    </>
  );
}
