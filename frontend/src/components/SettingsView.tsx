import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { AVAILABLE_THEMES, type DesktopSettingsDTO } from '../types/quorator';

interface SettingsViewProps {
  settings: DesktopSettingsDTO;
  onSave: (next: DesktopSettingsDTO) => Promise<void>;
  onRegenerateCert: () => Promise<void>;
}

export function SettingsView({ settings, onSave, onRegenerateCert }: SettingsViewProps) {
  const { t } = useTranslation();
  const [form, setForm] = useState<DesktopSettingsDTO>(settings);
  const [saving, setSaving] = useState(false);
  const [feedback, setFeedback] = useState<{ ok: boolean; msg: string } | null>(null);
  const lastSyncedKeyRef = useRef('');

  useEffect(() => {
    const key = JSON.stringify(settings);
    if (key !== lastSyncedKeyRef.current) {
      lastSyncedKeyRef.current = key;
      setForm(settings);
    }
  }, [settings]);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setSaving(true);
    setFeedback(null);
    try {
      await onSave(form);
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

  return (
    <form onSubmit={handleSubmit} className="glass-card p-5 flex flex-col gap-4">
      <h2 className="text-sm font-semibold">{t('settings.title')}</h2>

      {feedback && (
        <div
          className={`p-2.5 rounded-lg border text-xs ${
            feedback.ok
              ? 'border-brand-lime/40 bg-brand-lime/10 text-brand-lime'
              : 'border-brand-orange/40 bg-brand-orange/10 text-brand-orange'
          }`}
        >
          {feedback.msg}
        </div>
      )}

      <div className="grid grid-cols-1 md:grid-cols-3 gap-3">
        <label className="flex flex-col gap-1 text-xs">
          <span className="text-[var(--text-secondary)]">{t('settings.witnessName')}</span>
          <input
            type="text"
            required
            value={form.witness_name}
            onChange={(e) => setForm({ ...form, witness_name: e.target.value })}
            className="px-3 py-2 rounded-lg border text-xs"
          />
        </label>

        <label className="flex flex-col gap-1 text-xs">
          <span className="text-[var(--text-secondary)]">{t('settings.bindAddress')}</span>
          <input
            type="text"
            required
            value={form.bind}
            onChange={(e) => setForm({ ...form, bind: e.target.value })}
            className="px-3 py-2 rounded-lg border text-xs font-mono"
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
            className="px-3 py-2 rounded-lg border text-xs font-mono"
          />
        </label>
      </div>

      <div className="grid grid-cols-1 md:grid-cols-2 gap-3 items-end">
        <label className="flex flex-col gap-1 text-xs">
          <span className="text-[var(--text-secondary)]">{t('settings.tlsMode')}</span>
          <select
            value={form.tls_mode}
            onChange={(e) => setForm({ ...form, tls_mode: e.target.value })}
            className="px-3 py-2 rounded-lg border text-xs"
          >
            <option value="auto">{t('settings.tlsAuto')}</option>
            <option value="custom">{t('settings.tlsCustom')}</option>
            <option value="off">{t('settings.tlsOff')}</option>
          </select>
        </label>

        {form.tls_mode === 'auto' && (
          <div>
            <button
              type="button"
              onClick={handleRegen}
              className="px-3.5 py-2 rounded-lg border border-brand-blue/40 bg-brand-blue/10 text-brand-blue text-xs font-semibold cursor-pointer"
            >
              {t('settings.regenerateCert')}
            </button>
          </div>
        )}
      </div>

      {form.tls_mode === 'custom' && (
        <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
          <label className="flex flex-col gap-1 text-xs">
            <span className="text-[var(--text-secondary)]">{t('settings.certFile')}</span>
            <input
              type="text"
              required
              value={form.cert_file}
              onChange={(e) => setForm({ ...form, cert_file: e.target.value })}
              className="px-3 py-2 rounded-lg border text-xs font-mono"
            />
          </label>
          <label className="flex flex-col gap-1 text-xs">
            <span className="text-[var(--text-secondary)]">{t('settings.keyFile')}</span>
            <input
              type="text"
              required
              value={form.key_file}
              onChange={(e) => setForm({ ...form, key_file: e.target.value })}
              className="px-3 py-2 rounded-lg border text-xs font-mono"
            />
          </label>
        </div>
      )}

      <div className="border-t border-[var(--glass-border)] pt-4 flex flex-col gap-3">
        <h3 className="text-xs font-semibold uppercase tracking-wide text-[var(--text-secondary)]">
          {t('settings.desktopSection')}
        </h3>

        <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
          <label className="flex items-center gap-2 text-xs cursor-pointer">
            <input
              type="checkbox"
              checked={form.auto_start}
              onChange={(e) => setForm({ ...form, auto_start: e.target.checked })}
            />
            <span>{t('settings.autoStart')}</span>
          </label>

          <label className="flex items-center gap-2 text-xs cursor-pointer">
            <input
              type="checkbox"
              checked={form.minimize_to_tray}
              onChange={(e) => setForm({ ...form, minimize_to_tray: e.target.checked })}
            />
            <span>{t('settings.minimizeToTray')}</span>
          </label>
        </div>

        <div className="grid grid-cols-1 md:grid-cols-3 gap-3">
          <label className="flex flex-col gap-1 text-xs">
            <span className="text-[var(--text-secondary)]">{t('settings.theme')}</span>
            <select
              value={form.theme}
              onChange={(e) => setForm({ ...form, theme: e.target.value })}
              className="px-3 py-2 rounded-lg border text-xs"
            >
              {AVAILABLE_THEMES.map((themeKey) => (
                <option key={themeKey} value={themeKey}>
                  {t(`settings.themes.${themeKey}`)}
                </option>
              ))}
            </select>
          </label>

          <label className="flex flex-col gap-1 text-xs">
            <span className="text-[var(--text-secondary)]">{t('settings.language')}</span>
            <select
              value={form.language}
              onChange={(e) => setForm({ ...form, language: e.target.value })}
              className="px-3 py-2 rounded-lg border text-xs"
            >
              <option value="auto">{t('settings.langAuto')}</option>
              <option value="en">EN</option>
              <option value="es">ES</option>
              <option value="ca">CA</option>
            </select>
          </label>

          <label className="flex flex-col gap-1 text-xs">
            <span className="text-[var(--text-secondary)]">{t('settings.dataDir')}</span>
            <input
              type="text"
              readOnly
              value={form.data_dir}
              className="px-3 py-2 rounded-lg border text-xs font-mono opacity-75"
            />
          </label>
        </div>
      </div>

      <div className="flex justify-end pt-2">
        <button
          type="submit"
          disabled={saving}
          className="px-4 py-2 rounded-lg border border-brand-lime/40 bg-brand-lime/15 text-brand-lime text-xs font-semibold cursor-pointer disabled:opacity-50"
        >
          {t('settings.save')}
        </button>
      </div>
    </form>
  );
}
