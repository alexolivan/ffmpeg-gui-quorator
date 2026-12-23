import { useCallback, useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { detectLanguage } from './i18n';
import { wailsClient } from './services/wailsClient';
import { HeaderBar, type NavTab } from './components/HeaderBar';
import { LiveQuorumView } from './components/LiveQuorumView';
import { WitnessKeysView } from './components/WitnessKeysView';
import { SettingsView } from './components/SettingsView';
import type { DesktopSettingsDTO, DesktopSnapshot } from './types/quorator';

export function App() {
  const { t, i18n } = useTranslation();
  const [snap, setSnap] = useState<DesktopSnapshot | null>(null);
  const [errorMsg, setErrorMsg] = useState<string | null>(null);
  const [activeTab, setActiveTab] = useState<NavTab>('quorum');
  const [busyListener, setBusyListener] = useState(false);
  const lastAppearanceKeyRef = useRef('');

  const applyAppearance = useCallback(
    (settings: DesktopSettingsDTO) => {
      const appearanceKey = `${settings.theme || 'studio-dark'}|${settings.language || 'auto'}`;
      if (appearanceKey === lastAppearanceKeyRef.current) {
        return;
      }
      lastAppearanceKeyRef.current = appearanceKey;
      const theme = settings.theme || 'studio-dark';
      document.documentElement.setAttribute('data-theme', theme);
      if (settings.language && settings.language !== 'auto') {
        void i18n.changeLanguage(detectLanguage(settings.language));
      }
    },
    [i18n]
  );

  const refresh = useCallback(async () => {
    try {
      const data = await wailsClient.getSnapshot();
      setSnap(data);
      applyAppearance(data.settings);
      setErrorMsg(null);
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : String(err));
    }
  }, [applyAppearance]);

  useEffect(() => {
    void refresh();
    const unsub = wailsClient.onStateChange((next) => {
      setSnap(next);
      applyAppearance(next.settings);
    });
    return () => unsub();
  }, [refresh, applyAppearance]);

  const handleToggleListener = async () => {
    if (!snap) return;
    setBusyListener(true);
    try {
      if (snap.status.running) {
        await wailsClient.stopListener();
      } else {
        await wailsClient.startListener();
      }
      await refresh();
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : String(err));
    } finally {
      setBusyListener(false);
    }
  };

  if (!snap) {
    return (
      <main className="h-screen overflow-hidden flex items-center justify-center p-4 max-w-[1160px] w-full mx-auto">
        <div className="glass-card p-6 text-center text-xs text-[var(--text-secondary)]">
          {errorMsg || t('app.loading')}
        </div>
      </main>
    );
  }

  return (
    <main className="h-screen overflow-hidden flex flex-col p-3.5 max-w-[1160px] w-full mx-auto">
      {errorMsg && (
        <div className="mb-2.5 shrink-0 p-2.5 rounded-xl border border-brand-orange/40 bg-brand-orange/10 text-brand-orange text-xs">
          {errorMsg}
        </div>
      )}

      <HeaderBar
        status={snap.status}
        activeTab={activeTab}
        onSelectTab={setActiveTab}
        onToggleListener={() => void handleToggleListener()}
        busyListener={busyListener}
      />

      <div className="flex-1 min-h-0 flex flex-col overflow-hidden">
        {activeTab === 'quorum' && (
          <LiveQuorumView
            leases={snap.status.leases}
            events={snap.events}
            tokens={snap.tokens}
            onReleaseLease={async (key) => {
              await wailsClient.forceReleaseLease(key);
              await refresh();
            }}
          />
        )}

        {activeTab === 'keys' && (
          <WitnessKeysView
            tokens={snap.tokens}
            contenderErrors={snap.status.contender_errors || {}}
            suggestedEndpoints={snap.endpoints.endpoints}
            onGenerateToken={async (alias, endpoint) => {
              const res = await wailsClient.generateToken(alias, endpoint);
              await refresh();
              return res;
            }}
            onSetStatus={async (id, status) => {
              await wailsClient.setTokenStatus(id, status);
              await refresh();
            }}
            onDeleteToken={async (id) => {
              await wailsClient.deleteToken(id);
              await refresh();
            }}
          />
        )}

        {activeTab === 'settings' && (
          <SettingsView
            settings={snap.settings}
            onSave={async (next) => {
              await wailsClient.saveSettings(next);
              applyAppearance(next);
              await refresh();
            }}
            onRegenerateCert={async () => {
              await wailsClient.regenerateTLSCert();
              await refresh();
            }}
            onAnnounceNow={async () => {
              return wailsClient.announceNow();
            }}
          />
        )}
      </div>
    </main>
  );
}

export default App;
