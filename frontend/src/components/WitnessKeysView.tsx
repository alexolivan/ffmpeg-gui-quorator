import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import type { GenerateTokenResult, TokenView } from '../types/quorator';
import { GenerateTokenModal } from './GenerateTokenModal';

interface WitnessKeysViewProps {
  tokens: TokenView[];
  suggestedEndpoints: string[];
  onGenerateToken: (alias: string, endpoint: string) => Promise<GenerateTokenResult>;
  onSetStatus: (tokenID: string, status: string) => Promise<void>;
  onDeleteToken: (tokenID: string) => Promise<void>;
}

export function WitnessKeysView({
  tokens,
  suggestedEndpoints,
  onGenerateToken,
  onSetStatus,
  onDeleteToken,
}: WitnessKeysViewProps) {
  const { t } = useTranslation();
  const [modalOpen, setModalOpen] = useState(false);
  const [copiedId, setCopiedId] = useState<string | null>(null);

  const handleCopyTokenId = async (tokenId: string) => {
    try {
      await navigator.clipboard.writeText(tokenId);
      setCopiedId(tokenId);
      setTimeout(() => setCopiedId((prev) => (prev === tokenId ? null : prev)), 1500);
    } catch {
      // Clipboard may be unavailable.
    }
  };

  const statusBadge = (status: string) => {
    switch (status) {
      case 'active':
        return {
          label: t('keys.statusActive'),
          cls: 'border-brand-lime/40 bg-brand-lime/10 text-brand-lime',
        };
      case 'suspended':
        return {
          label: t('keys.statusSuspended'),
          cls: 'border-brand-orange/40 bg-brand-orange/10 text-brand-orange',
        };
      default:
        return {
          label: t('keys.statusRevoked'),
          cls: 'border-[var(--glass-border)] text-[var(--text-secondary)]',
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
      <section className="glass-card p-4 flex flex-col gap-3">
        <div className="flex items-center justify-between gap-3 flex-wrap">
          <h2 className="text-sm font-semibold">{t('keys.title')}</h2>
          <button
            type="button"
            onClick={() => setModalOpen(true)}
            className="px-3.5 py-2 rounded-lg border border-brand-lime/40 bg-brand-lime/15 text-brand-lime text-xs font-semibold cursor-pointer hover:border-brand-lime"
          >
            {t('keys.generateBtn')}
          </button>
        </div>

        {tokens.length === 0 ? (
          <p className="text-xs text-[var(--text-secondary)] py-6 text-center">
            {t('keys.emptyKeys')}
          </p>
        ) : (
          <div className="overflow-x-auto select-text">
            <table className="w-full text-left border-collapse text-xs select-text">
              <thead>
                <tr className="border-b border-[var(--glass-border)] text-[var(--text-secondary)] uppercase text-[10px]">
                  <th className="py-2 pr-3">{t('keys.alias')}</th>
                  <th className="py-2 pr-3">{t('keys.tokenId')}</th>
                  <th className="py-2 pr-3">{t('keys.status')}</th>
                  <th className="py-2 pr-3">{t('keys.lastPeerIp')}</th>
                  <th className="py-2 pr-3">{t('keys.lastCandidate')}</th>
                  <th className="py-2 pr-3">{t('keys.lastUsed')}</th>
                  <th className="py-2 text-right">{t('keys.actions')}</th>
                </tr>
              </thead>
              <tbody>
                {tokens.map((tok) => {
                  const badge = statusBadge(tok.status);
                  return (
                    <tr key={tok.token_id} className="border-b border-[var(--glass-border)]/50">
                      <td className="py-2 pr-3 font-medium truncate max-w-[140px]" title={tok.alias}>
                        {tok.alias}
                      </td>
                      <td className="py-2 pr-3 font-mono text-[var(--text-secondary)] whitespace-nowrap">
                        <span className="inline-flex items-center gap-1.5">
                          <span className="select-all">{tok.token_id}</span>
                          <button
                            type="button"
                            onClick={() => void handleCopyTokenId(tok.token_id)}
                            className="px-1.5 py-0.5 text-[10px] rounded border border-[var(--glass-border)] hover:border-brand-lime/50 text-[var(--text-primary)] cursor-pointer"
                          >
                            {copiedId === tok.token_id ? t('app.copied') : t('app.copy')}
                          </button>
                        </span>
                      </td>
                      <td className="py-2 pr-3">
                        <span className={`text-[10px] font-mono px-2 py-0.5 rounded-full border ${badge.cls}`}>
                          {badge.label}
                        </span>
                      </td>
                      <td className="py-2 pr-3 font-mono">{tok.last_peer_ip || '-'}</td>
                      <td className="py-2 pr-3 font-mono truncate max-w-[140px]" title={tok.last_candidate_id || '-'}>
                        {tok.last_candidate_id || '-'}
                      </td>
                      <td className="py-2 pr-3 font-mono text-[var(--text-secondary)] whitespace-nowrap">
                        {tok.last_used_at || '-'}
                      </td>
                      <td className="py-2 text-right whitespace-nowrap">
                        <div className="inline-flex items-center gap-1.5">
                          {tok.status === 'active' ? (
                            <button
                              type="button"
                              onClick={() => void onSetStatus(tok.token_id, 'suspended')}
                              className="px-2 py-1 rounded border border-brand-orange/40 text-brand-orange text-[11px] cursor-pointer"
                            >
                              {t('keys.suspend')}
                            </button>
                          ) : tok.status === 'suspended' ? (
                            <button
                              type="button"
                              onClick={() => void onSetStatus(tok.token_id, 'active')}
                              className="px-2 py-1 rounded border border-brand-lime/40 text-brand-lime text-[11px] cursor-pointer"
                            >
                              {t('keys.activate')}
                            </button>
                          ) : null}
                          {tok.status !== 'revoked' && (
                            <button
                              type="button"
                              onClick={() => void onSetStatus(tok.token_id, 'revoked')}
                              className="px-2 py-1 rounded border border-[var(--glass-border)] text-[var(--text-secondary)] text-[11px] cursor-pointer"
                            >
                              {t('keys.revoke')}
                            </button>
                          )}
                          <button
                            type="button"
                            onClick={() => handleDelete(tok)}
                            className="px-2 py-1 rounded border border-[var(--glass-border)] text-[var(--text-secondary)] hover:text-brand-orange text-[11px] cursor-pointer"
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
