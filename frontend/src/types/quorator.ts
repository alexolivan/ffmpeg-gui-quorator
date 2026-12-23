export type ThemeName =
  | 'studio-dark'
  | 'cyberpunk'
  | 'nordic-frost'
  | 'broadcast-light'
  | 'warm-paper';

export const AVAILABLE_THEMES: ThemeName[] = [
  'studio-dark',
  'cyberpunk',
  'nordic-frost',
  'broadcast-light',
  'warm-paper',
];

export interface LeaseSnapshot {
  trigger_key: string;
  leader_node_id: string;
  leader_alias?: string;
  leader_weight: number;
  epoch: number;
  ttl_seconds: number;
  lease_remaining_seconds: number;
}

export interface VoterEvent {
  timestamp: string;
  event: string;
  trigger_key: string;
  node_id?: string;
  node_alias?: string;
  epoch: number;
}

export interface TokenView {
  token_id: string;
  alias: string;
  endpoint: string;
  status: 'active' | 'suspended' | 'revoked' | string;
  created_at: string;
  last_used_at?: string;
  last_peer_ip?: string;
  last_candidate_id?: string;
  shared_peers?: string[];
}

export interface StatusResponse {
  name: string;
  node_id: string;
  version: string;
  running: boolean;
  listen_addr: string;
  scheme: string;
  tls_mode: string;
  data_dir: string;
  uptime_seconds: number;
  tokens_total: number;
  tokens_active: number;
  beacon_enabled: boolean;
  beacon_port: number;
  contenders: string[];
  contender_errors?: Record<string, string>;
  local_ips: string[];
  leases: LeaseSnapshot[];
  recent_events: VoterEvent[];
}

export interface EndpointsResponse {
  local_ips: string[];
  endpoints: string[];
}

export interface DesktopSettingsDTO {
  witness_name: string;
  bind: string;
  port: number;
  tls_mode: string;
  cert_file: string;
  key_file: string;
  data_dir: string;
  auto_start: boolean;
  minimize_to_tray: boolean;
  language: string;
  theme: string;
  beacon_enabled: boolean;
  beacon_port: number;
  beacon_interval_seconds: number;
  contenders: string[];
}

export interface ContenderResult {
  url: string;
  host: string;
  ok: boolean;
  error?: string;
}

export interface AnnounceReport {
  beacon_sent: boolean;
  contenders_attempted: number;
  contenders_succeeded: number;
  local_ips: string[];
  results?: ContenderResult[];
  errors?: string[];
}

export interface DesktopSnapshot {
  status: StatusResponse;
  tokens: TokenView[];
  events: VoterEvent[];
  endpoints: EndpointsResponse;
  settings: DesktopSettingsDTO;
}

export interface GenerateTokenResult {
  token: TokenView;
  join_token: string;
}
