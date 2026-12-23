import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import type { GenerateTokenResult } from '../types/quorator';
import { ThemedSelect } from './ThemedSelect';

interface GenerateTokenModalProps {
  open: boolean;
  suggestedEndpoints: string[];
  onClose: () => void;
  onGenerate: (alias: string, endpoint: string) => Promise<GenerateTokenResult>;
}

export function GenerateTokenModal({
  open,
  suggestedEndpoints,
  onClose,
  onGenerate,
}: GenerateTokenModalProps) {
  const { t } = useTranslation();
  const [alias, setAlias] = useState('');
  const [endpoint, setEndpoint] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [errorMsg, setErrorMsg] = useState<string | null>(null);
  const [result, setResult] = useState<GenerateTokenResult | null>(null);
  const [copied, setCopied] = useState(false);
  const prevOpenRef = useRef(false);

  useEffect(() => {
    const justOpened = open && !prevOpenRef.current;
    prevOpenRef.current = open;
    if (justOpened) {
      setAlias('');
      setEndpoint(suggestedEndpoints[0] || 'https://127.0.0.1:9443');
      setResult(null);
      setErrorMsg(null);
      setCopied(false);
    }
  }, [open, suggestedEndpoints]);

  if (!open) return null;

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setSubmitting(true);
    setErrorMsg(null);
    try {
      const res = await onGenerate(alias, endpoint);
      setResult(res);
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : String(err));
    } finally {
      setSubmitting(false);
    }
  };

  const handleCopyToken = async () => {
    if (!result) return;
    try {
      await navigator.clipboard.writeText(result.join_token);
      setCopied(true);
      setTimeout(() => setCopied(false), 1500);
    } catch {
      // Ignore clipboard failures
    }
  };

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center p-4 bg-[var(--bg-dark)]/80 backdrop-blur-sm">
      <div className="glass-card w-full max-w-lg p-5 flex flex-col gap-4">
        <div className="flex items-center justify-between">
          <h3 className="text-base font-semibold">{t('modal.title')}</h3>
          <button
            type="button"
            onClick={onClose}
            className="text-xs px-2.5 py-1 rounded border border-[var(--glass-border)] text-[var(--text-secondary)] hover:text-[var(--text-primary)] cursor-pointer"
          >
            {t('app.close')}
          </button>
        </div>

        {errorMsg && (
          <div className="p-2.5 rounded-lg border border-brand-orange/40 bg-brand-orange/10 text-brand-orange text-xs">
            {errorMsg}
          </div>
        )}

        {!result ? (
          <form onSubmit={handleSubmit} className="flex flex-col gap-3">
            <label className="flex flex-col gap-1 text-xs">
              <span className="text-[var(--text-secondary)]">{t('modal.aliasLabel')}</span>
              <input
                type="text"
                required
                value={alias}
                onChange={(e) => setAlias(e.target.value)}
                placeholder={t('modal.aliasPlaceholder')}
                className="px-3 py-2 rounded-lg border text-xs"
              />
            </label>

            {suggestedEndpoints.length > 0 && (
              <div className="flex flex-col gap-1 text-xs">
                <span className="text-[var(--text-secondary)]">{t('modal.localIpLabel')}</span>
                <ThemedSelect
                  ariaLabel={t('modal.localIpLabel')}
                  value={suggestedEndpoints.includes(endpoint) ? endpoint : '__custom__'}
                  onChange={(nextVal) => {
                    if (nextVal !== '__custom__') {
                      setEndpoint(nextVal);
                    }
                  }}
                  mono
                  buttonClassName="px-3 py-2 text-xs"
                  options={[
                    ...suggestedEndpoints.map((ep) => ({ value: ep, label: ep })),
                    ...(!suggestedEndpoints.includes(endpoint)
                      ? [{ value: '__custom__', label: endpoint }]
                      : []),
                  ]}
                />
              </div>
            )}

            <label className="flex flex-col gap-1 text-xs">
              <span className="text-[var(--text-secondary)]">{t('modal.endpointLabel')}</span>
              <input
                type="text"
                required
                value={endpoint}
                onChange={(e) => setEndpoint(e.target.value)}
                className="px-3 py-2 rounded-lg border text-xs font-mono"
              />
            </label>

            <div className="flex justify-end gap-2 pt-2">
              <button
                type="button"
                onClick={onClose}
                className="px-3.5 py-2 rounded-lg border border-[var(--glass-border)] text-xs cursor-pointer"
              >
                {t('app.cancel')}
              </button>
              <button
                type="submit"
                disabled={submitting}
                className="px-4 py-2 rounded-lg border border-brand-lime/40 bg-brand-lime/15 text-brand-lime text-xs font-semibold cursor-pointer disabled:opacity-50"
              >
                {t('modal.generate')}
              </button>
            </div>
          </form>
        ) : (
          <div className="flex flex-col gap-3">
            <div className="text-xs text-[var(--text-secondary)]">{t('modal.resultLabel')}</div>
            <div className="p-3 rounded-lg border border-brand-lime/40 bg-[var(--input-bg)] font-mono text-xs break-all select-all">
              {result.join_token}
            </div>
            <p className="text-xs text-[var(--text-secondary)] leading-relaxed">{t('modal.hint')}</p>
            <div className="flex justify-end gap-2 pt-1">
              <button
                type="button"
                onClick={handleCopyToken}
                className="px-4 py-2 rounded-lg border border-brand-lime/40 bg-brand-lime/15 text-brand-lime text-xs font-semibold cursor-pointer"
              >
                {copied ? t('app.copied') : t('app.copy')}
              </button>
              <button
                type="button"
                onClick={onClose}
                className="px-3.5 py-2 rounded-lg border border-[var(--glass-border)] text-xs cursor-pointer"
              >
                {t('app.close')}
              </button>
            </div>
          </div>
        )}
      </div>
    </div>
  );
}
