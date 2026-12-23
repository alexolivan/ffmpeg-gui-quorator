import type {
  AnnounceReport,
  DesktopSettingsDTO,
  DesktopSnapshot,
  GenerateTokenResult,
} from '../types/quorator';

interface WailsAppBinding {
  GetSnapshot(): Promise<DesktopSnapshot>;
  StartListener(): Promise<void>;
  StopListener(): Promise<void>;
  GenerateToken(alias: string, endpoint: string): Promise<GenerateTokenResult>;
  SetTokenStatus(tokenID: string, status: string): Promise<void>;
  DeleteToken(tokenID: string): Promise<void>;
  ForceReleaseLease(triggerKey: string): Promise<boolean>;
  SaveSettings(req: DesktopSettingsDTO): Promise<void>;
  RegenerateTLSCert(): Promise<void>;
  ListLocalIPs(): Promise<string[]>;
  AnnounceNow(): Promise<AnnounceReport>;
}

interface WailsRuntime {
  EventsOn(eventName: string, callback: (data: unknown) => void): () => void;
}

function getAppBinding(): WailsAppBinding {
  const win = window as unknown as { go?: { main?: { App?: WailsAppBinding } } };
  const app = win.go?.main?.App;
  if (!app) {
    throw new Error('Wails App binding is not available');
  }
  return app;
}

export const wailsClient = {
  getSnapshot: () => getAppBinding().GetSnapshot(),
  startListener: () => getAppBinding().StartListener(),
  stopListener: () => getAppBinding().StopListener(),
  generateToken: (alias: string, endpoint: string) => getAppBinding().GenerateToken(alias, endpoint),
  setTokenStatus: (tokenID: string, status: string) => getAppBinding().SetTokenStatus(tokenID, status),
  deleteToken: (tokenID: string) => getAppBinding().DeleteToken(tokenID),
  forceReleaseLease: (triggerKey: string) => getAppBinding().ForceReleaseLease(triggerKey),
  saveSettings: (req: DesktopSettingsDTO) => getAppBinding().SaveSettings(req),
  regenerateTLSCert: () => getAppBinding().RegenerateTLSCert(),
  listLocalIPs: () => getAppBinding().ListLocalIPs(),
  announceNow: () => getAppBinding().AnnounceNow(),
  onStateChange: (cb: (snap: DesktopSnapshot) => void): (() => void) => {
    const win = window as unknown as { runtime?: WailsRuntime };
    if (!win.runtime?.EventsOn) {
      return () => {};
    }
    return win.runtime.EventsOn('quorator:state', (data) => {
      if (data && typeof data === 'object') {
        cb(data as DesktopSnapshot);
      }
    });
  },
};
