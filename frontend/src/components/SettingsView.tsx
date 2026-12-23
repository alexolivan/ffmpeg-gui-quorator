import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { AVAILABLE_THEMES, type AnnounceReport, type DesktopSettingsDTO } from '../types/quorator';
import { ThemedSelect } from './ThemedSelect';

interface SettingsViewProps {
  settings: DesktopSettingsDTO;
  onSave: (next: DesktopSettingsDTO) => Promise<void>;
  onRegenerateCert: () => Promise<void>;
  onAnnounceNow: () => Promise<AnnounceReport>;
}

export function SettingsView({ settings, onSave, onRegenerateCert, onAnnounceNow }: SettingsViewProps) {
  const { t } = useTranslation();
  const [form, setForm] = useState<DesktopSettingsDTO>(settings);
  const [contendersText, setContendersText] = useState((settings.contenders || []).join(', '));
  const [saving, setSaving] = useState(false);
  const [announcing, setAnnouncing] = useState(false);
  const [feedback, setFeedback] = useState<{ ok: boolean; msg: string } | null>(null);
  const lastSyncedKeyRef = useRef('');
  const committedThemeRef = useRef(settings.theme || 'studio-dark');

  useEffect(() => {
    const key = JSON.stringify(settings);
    if (key !== lastSyncedKeyRef.current) {
      lastSyncedKeyRef.current = key;
      committedThemeRef.current = settings.theme || 'studio-dark';
      setForm(settings);
      setContendersText((settings.contenders || []).join(', '));
    }
  }, [settings]);

  useEffect(() => {
    return () => {
      document.documentElement.setAttribute('data-theme', committedThemeRef.current);
    };
  }, []);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setSaving(true);
    setFeedback(null);
    try {
      const contenders = contendersText
        .split(/[\s,;]+/)
        .map((s) => s.trim().replace(/\/+$/, ''))
        .filter(Boolean);
      await onSave({ ...form, contenders });
      committedThemeRef.current = form.theme || 'studio-dark';
      setFeedback({ ok: true, msg: t('settings.saved') });
    } catch (err) {
      setFeedback({ ok: false, msg: err instanceof Error ? err.message : String(err) });
    } finally {
      setSaving(false);
    }
  };

  const handleRegen = async () => {
    setFeedback(null);
    try {
      await onRegenerateCert();
      setFeedback({ ok: true, msg: t('settings.certRegenerated') });
    } catch (err) {
      setFeedback({ ok: false, msg: err instanceof Error ? err.message : String(err) });
    }
  };

  const handleAnnounceNow = async () => {
    setAnnouncing(true);
    setFeedback(null);
    try {
      const rep = await onAnnounceNow();
      const hasErrors = Boolean(rep.errors && rep.errors.length > 0);
      const failedItems = (rep.results || [])
        .filter((r) => !r.ok)
        .map((r) => `${r.host || r.url}${r.error ? ` (${r.error})` : ''}`);
      const failedSummary = failedItems.length > 0 ? failedItems.join(', ') : (rep.errors || []).join(', ');
      setFeedback({
        ok: !hasErrors,
        msg: hasErrors
          ? t('settings.announcedPartial', {
              beacon: rep.beacon_sent ? 'OK' : 'OFF',
              ok: rep.contenders_succeeded,
              total: rep.contenders_attempted,
              failed: failedSummary,
            })
          : t('settings.announcedOk', {
              beacon: rep.beacon_sent ? 'OK' : 'OFF',
              ok: rep.contenders_succeeded,
              total: rep.contenders_attempted,
            }),
      });
    } catch (err) {
      setFeedback({ ok: false, msg: err instanceof Error ? err.message : String(err) });
    } finally {
      setAnnouncing(false);
    }
  };

  return (
    <form onSubmit={handleSubmit} className="flex-1 min-h-0 flex flex-col gap-3">
      <div className="flex-1 min-h-0 grid grid-cols-1 lg:grid-cols-2 gap-3.5 overflow-hidden">
        {/* Left column: Witness identity, RPC endpoint, TLS & Storage */}
        <section className="glass-card p-4 flex flex-col gap-3 min-h-0 overflow-hidden">
          <h2 className="text-sm font-semibold truncate">{t('settings.title')}</h2>

          <label className="flex flex-col gap-1 text-xs">
            <span className="text-[var(--text-secondary)]">{t('settings.witnessName')}</span>
            <input
              type="text"
              required
              value={form.witness_name}
              onChange={(e) => setForm({ ...form, witness_name: e.target.value })}
              className="px-2.5 py-1.5 rounded-lg border text-xs"
            />
          </label>

          <div className="grid grid-cols-3 gap-2.5">
            <label className="col-span-2 flex flex-col gap-1 text-xs">
              <span className="text-[var(--text-secondary)]">{t('settings.bindAddress')}</span>
              <input
                type="text"
                required
                value={form.bind}
                onChange={(e) => setForm({ ...form, bind: e.target.value })}
                className="px-2.5 py-1.5 rounded-lg border text-xs font-mono"
              />
            </label>

            <label className="flex flex-col gap-1 text-xs">
              <span className="text-[var(--text-secondary)]">{t('settings.rpcPort')}</span>
              <input
                type="number"
                min={1}
                max={65535}
                required
                value={form.port}
                onChange={(e) => setForm({ ...form, port: Number(e.target.value) || 9443 })}
                className="px-2.5 py-1.5 rounded-lg border text-xs font-mono"
              />
            </label>
          </div>

          <div className="flex flex-col gap-1 text-xs">
            <span className="text-[var(--text-secondary)]">{t('settings.tlsMode')}</span>
            <ThemedSelect
              ariaLabel={t('settings.tlsMode')}
              value={form.tls_mode}
              onChange={(nextTls) => setForm({ ...form, tls_mode: nextTls })}
              options={[
                { value: 'auto', label: t('settings.tlsAuto') },
                { value: 'custom', label: t('settings.tlsCustom') },
                { value: 'off', label: t('settings.tlsOff') },
              ]}
            />
          </div>

          {form.tls_mode === 'auto' && (
            <div>
              <button
                type="button"
                onClick={handleRegen}
                className="px-3 py-1.5 rounded-lg border border-brand-blue/40 bg-brand-blue/10 text-brand-blue text-xs font-semibold cursor-pointer"
              >
                {t('settings.regenerateCert')}
              </button>
            </div>
          )}

          {form.tls_mode === 'custom' && (
            <div className="grid grid-cols-1 gap-2.5">
              <label className="flex flex-col gap-1 text-xs">
                <span className="text-[var(--text-secondary)]">{t('settings.certFile')}</span>
                <input
                  type="text"
                  required
                  value={form.cert_file}
                  onChange={(e) => setForm({ ...form, cert_file: e.target.value })}
                  className="px-2.5 py-1.5 rounded-lg border text-xs font-mono"
                />
              </label>
              <label className="flex flex-col gap-1 text-xs">
                <span className="text-[var(--text-secondary)]">{t('settings.keyFile')}</span>
                <input
                  type="text"
                  required
                  value={form.key_file}
                  onChange={(e) => setForm({ ...form, key_file: e.target.value })}
                  className="px-2.5 py-1.5 rounded-lg border text-xs font-mono"
                />
              </label>
            </div>
          )}

          <label className="flex flex-col gap-1 text-xs mt-auto pt-2 border-t border-[var(--glass-border)]">
            <span className="text-[var(--text-secondary)]">{t('settings.dataDir')}</span>
            <input
              type="text"
              readOnly
              value={form.data_dir}
              title={form.data_dir}
              className="px-2.5 py-1.5 rounded-lg border text-[11px] font-mono opacity-80 truncate select-text"
            />
          </label>
        </section>

        {/* Right column: Discovery & DHCP Resilience + Desktop Behavior & Appearance */}
        <section className="glass-card p-4 flex flex-col gap-3 min-h-0 overflow-hidden">
          <div className="flex items-center justify-between gap-2">
            <h3 className="text-xs font-semibold uppercase tracking-wide text-[var(--text-secondary)] truncate">
              {t('settings.discoverySection')}
            </h3>
            <button
              type="button"
              disabled={announcing}
              onClick={handleAnnounceNow}
              className="shrink-0 px-2.5 py-1 rounded-lg border border-brand-blue/40 bg-brand-blue/10 text-brand-blue text-[11px] font-semibold cursor-pointer disabled:opacity-50 whitespace-nowrap"
            >
              {t('settings.announceNow')}
            </button>
          </div>

          <label className="flex items-center gap-2 text-xs cursor-pointer">
            <input
              type="checkbox"
              checked={form.beacon_enabled}
              onChange={(e) => setForm({ ...form, beacon_enabled: e.target.checked })}
            />
            <span className="truncate">{t('settings.beaconEnabled')}</span>
          </label>

          <div className="grid grid-cols-2 gap-2.5">
            <label className="flex flex-col gap-1 text-xs">
              <span className="text-[var(--text-secondary)] truncate">{t('settings.beaconPort')}</span>
              <input
                type="number"
                min={1}
                max={65535}
                required
                value={form.beacon_port}
                onChange={(e) => setForm({ ...form, beacon_port: Number(e.target.value) || 59990 })}
                className="px-2.5 py-1.5 rounded-lg border text-xs font-mono"
              />
            </label>

            <label className="flex flex-col gap-1 text-xs">
              <span className="text-[var(--text-secondary)] truncate">{t('settings.beaconInterval')}</span>
              <input
                type="number"
                min={2}
                max={60}
                required
                value={form.beacon_interval_seconds}
                onChange={(e) =>
                  setForm({ ...form, beacon_interval_seconds: Number(e.target.value) || 5 })
                }
                className="px-2.5 py-1.5 rounded-lg border text-xs font-mono"
              />
            </label>
          </div>

          <label className="flex flex-col gap-1 text-xs">
            <span className="text-[var(--text-secondary)] truncate">{t('settings.contendersLabel')}</span>
            <input
              type="text"
              value={contendersText}
              onChange={(e) => setContendersText(e.target.value)}
              placeholder={t('settings.contendersPlaceholder')}
              className="px-2.5 py-1.5 rounded-lg border text-xs font-mono"
            />
            <span className="text-[11px] text-[var(--text-secondary)] leading-snug line-clamp-2" title={t('settings.contendersHint')}>
              {t('settings.contendersHint')}
            </span>
          </label>

          <div className="border-t border-[var(--glass-border)] pt-3 mt-auto flex flex-col gap-2.5">
            <h3 className="text-xs font-semibold uppercase tracking-wide text-[var(--text-secondary)] truncate">
              {t('settings.desktopSection')}
            </h3>

            <label className="flex items-center gap-2 text-xs cursor-pointer">
              <input
                type="checkbox"
                checked={form.auto_start}
                onChange={(e) => setForm({ ...form, auto_start: e.target.checked })}
              />
              <span className="truncate">{t('settings.autoStart')}</span>
            </label>

            <label className="flex items-center gap-2 text-xs cursor-pointer">
              <input
                type="checkbox"
                checked={form.minimize_to_tray}
                onChange={(e) => setForm({ ...form, minimize_to_tray: e.target.checked })}
              />
              <span className="truncate">{t('settings.minimizeToTray')}</span>
            </label>

            <div className="grid grid-cols-2 gap-2.5">
              <div className="flex flex-col gap-1 text-xs">
                <span className="text-[var(--text-secondary)]">{t('settings.theme')}</span>
                <ThemedSelect
                  ariaLabel={t('settings.theme')}
                  value={form.theme}
                  onChange={(nextTheme) => {
                    document.documentElement.setAttribute('data-theme', nextTheme);
                    setForm({ ...form, theme: nextTheme });
                  }}
                  options={AVAILABLE_THEMES.map((themeKey) => ({
                    value: themeKey,
                    label: t(`settings.themes.${themeKey}`),
                  }))}
                />
              </div>

              <div className="flex flex-col gap-1 text-xs">
                <span className="text-[var(--text-secondary)]">{t('settings.language')}</span>
                <ThemedSelect
                  ariaLabel={t('settings.language')}
                  value={form.language}
                  onChange={(nextLang) => setForm({ ...form, language: nextLang })}
                  options={[
                    { value: 'auto', label: t('settings.langAuto') },
                    { value: 'en', label: 'EN' },
                    { value: 'es', label: 'ES' },
                    { value: 'ca', label: 'CA' },
                  ]}
                />
              </div>
            </div>
          </div>
        </section>
      </div>

      {/* Compact fixed footer bar */}
      <footer className="glass-card shrink-0 px-4 py-2.5 flex items-center justify-between gap-3">
        <div className="min-w-0 flex-1">
          {feedback && (
            <span
              className={`text-xs truncate block ${
                feedback.ok ? 'text-brand-lime' : 'text-brand-orange'
              }`}
              title={feedback.msg}
            >
              {feedback.msg}
            </span>
          )}
        </div>
        <button
          type="submit"
          disabled={saving}
          className="shrink-0 px-4 py-1.5 rounded-lg border border-brand-lime/40 bg-brand-lime/15 text-brand-lime text-xs font-semibold cursor-pointer disabled:opacity-50 whitespace-nowrap"
        >
          {t('settings.save')}
        </button>
      </footer>
    </form>
  );
}
