export type NodeType = 'meta' | 'data';

export interface Setting {
  section: string;
  key: string;
  value: string;
}

export interface ConfigSection {
  name: string;
  settings: Setting[];
}

export interface SchemaSetting {
  scope: string;
  section: string;
  key: string;
  type: string;
  default: string;
  description: string;
  env?: string;
  sensitive?: boolean;
  highImpact?: boolean;
}

export interface ConfigResponse {
  raw: string;
  sections: ConfigSection[];
  changed: boolean;
  schema: SchemaSetting[];
}

export interface PendingChange {
  type: string;
  section: string;
  key: string;
  value: string;
}

export interface PendingResponse {
  changes: PendingChange[];
  count: number;
}

export interface AppTargets {
  namespace: string;
  metaConfigMap: string;
  dataConfigMap: string;
  metaConfigKey: string;
  dataConfigKey: string;
  metaStatefulSet: string;
  dataStatefulSet: string;
}

export interface ConnectionStatus {
  configured: boolean;
  mode?: string;
  apiServer?: string;
  context?: string;
  targets?: AppTargets;
  connected?: boolean;
  lastError?: string;
  insecureTLS?: boolean;
}

export interface ConnectionRequest {
  mode: string;
  kubeconfig: string;
  context: string;
  namespace: string;
  metaConfigMap: string;
  dataConfigMap: string;
  metaConfigKey: string;
  dataConfigKey: string;
  metaStatefulSet: string;
  dataStatefulSet: string;
  insecureTLS: boolean;
}

export interface PreflightFinding {
  severity: string;
  code: string;
  section: string;
  key: string;
  message: string;
}

export interface PreflightResult {
  ok: boolean;
  validated: number;
  warnings: string[];
  findings: PreflightFinding[];
  summary: {
    critical: number;
    warn: number;
  };
}

export interface LicenseResponse {
  secret?: string;
  license?: unknown;
}

export type ToastKind = 'success' | 'error' | 'info';

export interface ToastMessage {
  id: number;
  kind: ToastKind;
  text: string;
}