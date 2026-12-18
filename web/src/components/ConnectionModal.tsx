import { useEffect, useState } from 'react';
import { Loader2, PlugZap, X } from 'lucide-react';
import { api } from '../api';
import type { ConnectionRequest, ConnectionStatus, ToastKind } from '../types';
import { errorMessage } from '../hooks/useConfigEditor';

interface ConnectionModalProps {
  open: boolean;
  status: ConnectionStatus | null;
  onClose: () => void;
  onSaved: () => void;
  notify: (kind: ToastKind, text: string) => void;
}

const defaults = {
  namespace: 'v1-enterprise',
  metaConfigMap: 'influxdb-enterprise-v1-meta',
  dataConfigMap: 'influxdb-enterprise-v1-data',
  metaConfigKey: 'influxdb-meta.conf',
  dataConfigKey: 'influxdb.conf',
  metaStatefulSet: 'influxdb-enterprise-v1-meta',
  dataStatefulSet: 'influxdb-enterprise-v1-data',
};

export function ConnectionModal({
  open,
  status,
  onClose,
  onSaved,
  notify,
}: ConnectionModalProps) {
  const [mode, setMode] = useState('in-cluster');
  const [kubeconfig, setKubeconfig] = useState('');
  const [context, setContext] = useState('');
  const [contexts, setContexts] = useState<string[]>([]);
  const [fields, setFields] = useState(defaults);
  const [insecureTLS, setInsecureTLS] = useState(false);
  const [busy, setBusy] = useState(false);
  const [result, setResult] = useState('No test run yet.');

  useEffect(() => {
    if (!open) return;
    const targets = status?.targets;
    setMode(status?.mode ?? 'in-cluster');
    setContext(status?.context ?? '');
    setContexts(status?.context ? [status.context] : []);
    setInsecureTLS(!!status?.insecureTLS);
    setFields({
      namespace: targets?.namespace ?? defaults.namespace,
      metaConfigMap: targets?.metaConfigMap ?? defaults.metaConfigMap,
      dataConfigMap: targets?.dataConfigMap ?? defaults.dataConfigMap,
      metaConfigKey: targets?.metaConfigKey ?? defaults.metaConfigKey,
      dataConfigKey: targets?.dataConfigKey ?? defaults.dataConfigKey,
      metaStatefulSet: targets?.metaStatefulSet ?? defaults.metaStatefulSet,
      dataStatefulSet: targets?.dataStatefulSet ?? defaults.dataStatefulSet,
    });
    setResult(status?.lastError ? `Last error: ${status.lastError}` : 'No test run yet.');
  }, [open, status]);

  useEffect(() => {
    if (!open) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') onClose();
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [open, onClose]);

  if (!open) return null;

  const payload = (): ConnectionRequest => ({
    mode,
    kubeconfig,
    context,
    ...fields,
    insecureTLS,
  });

  function updateField(name: keyof typeof defaults, value: string) {
    setFields((current) => ({ ...current, [name]: value }));
  }

  async function loadContexts() {
    setBusy(true);
    try {
      const response = await api.loadContexts(payload());
      setContexts(response.contexts ?? []);
      setContext(response.selected ?? '');
      setResult(`Loaded ${(response.contexts ?? []).length} context(s).`);
    } catch (error) {
      setResult(`Context load failed: ${errorMessage(error)}`);
    } finally {
      setBusy(false);
    }
  }

  async function testConnection() {
    setBusy(true);
    try {
      const response = await api.testConnection(payload());
      const checks = response.result?.checks ?? {};
      const entries = Object.entries(checks);
      const ok = entries.length > 0 && entries.every(([, value]) => value);
      setResult(
        entries.length
          ? `${ok ? 'Passed' : 'Partial'}: ${entries
              .map(([name, value]) => `${name}=${value ? 'ok' : 'failed'}`)
              .join(', ')}`
          : 'Connection test returned no checks.',
      );
    } catch (error) {
      setResult(`Test failed: ${errorMessage(error)}`);
    } finally {
      setBusy(false);
    }
  }

  async function saveConnection() {
    setBusy(true);
    try {
      await api.saveConnection(payload());
      notify('success', 'Connection saved.');
      onSaved();
      onClose();
    } catch (error) {
      const message = errorMessage(error);
      setResult(`Save failed: ${message}`);
      notify('error', `Save connection failed: ${message}`);
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="modal-backdrop" onMouseDown={(event) => {
      if (event.target === event.currentTarget) onClose();
    }}>
      <div className="modal" role="dialog" aria-modal="true" aria-label="Cluster connection">
        <header className="modal-header">
          <div>
            <h2>Cluster connection</h2>
            <p>Connect with the in-cluster service account or a pasted kubeconfig.</p>
          </div>
          <button className="icon-button" onClick={onClose} aria-label="Close">
            <X size={17} />
          </button>
        </header>

        <div className="modal-body">
          <div className="radio-row">
            <label className={mode === 'in-cluster' ? 'selected' : ''}>
              <input
                type="radio"
                name="connection-mode"
                checked={mode === 'in-cluster'}
                onChange={() => setMode('in-cluster')}
              />
              In-cluster service account
            </label>
            <label className={mode === 'kubeconfig' ? 'selected' : ''}>
              <input
                type="radio"
                name="connection-mode"
                checked={mode === 'kubeconfig'}
                onChange={() => setMode('kubeconfig')}
              />
              External kubeconfig
            </label>
          </div>

          {mode === 'kubeconfig' && (
            <div className="kubeconfig-block">
              <label className="field">
                <span>Kubeconfig content</span>
                <textarea
                  value={kubeconfig}
                  onChange={(event) => setKubeconfig(event.target.value)}
                  placeholder="apiVersion: v1&#10;clusters: ..."
                  spellCheck={false}
                  autoComplete="off"
                />\n              </label>
              <div className="inline-actions">
                <button className="btn btn-secondary" onClick={loadContexts} disabled={busy}>
                  Load contexts
                </button>
                <span className="hint">Use inline certificate data when possible.</span>
              </div>
            </div>
          )}

          <div className="field-grid">
            <label className="field">
              <span>Context</span>
              <select value={context} onChange={(event) => setContext(event.target.value)}>
                <option value="">(default / current context)</option>
                {contexts.map((item) => (
                  <option value={item} key={item}>
                    {item}
                  </option>
                ))}
              </select>
            </label>
            <Field label="Namespace" value={fields.namespace} onChange={(v) => updateField('namespace', v)} />
            <Field label="Meta ConfigMap" value={fields.metaConfigMap} onChange={(v) => updateField('metaConfigMap', v)} />
            <Field label="Data ConfigMap" value={fields.dataConfigMap} onChange={(v) => updateField('dataConfigMap', v)} />
            <Field label="Meta config key" value={fields.metaConfigKey} onChange={(v) => updateField('metaConfigKey', v)} />
            <Field label="Data config key" value={fields.dataConfigKey} onChange={(v) => updateField('dataConfigKey', v)} />
            <Field label="Meta StatefulSet" value={fields.metaStatefulSet} onChange={(v) => updateField('metaStatefulSet', v)} />
            <Field label="Data StatefulSet" value={fields.dataStatefulSet} onChange={(v) => updateField('dataStatefulSet', v)} />
          </div>

          <label className="checkbox-row">
            <input
              type="checkbox"
              checked={insecureTLS}
              onChange={(event) => setInsecureTLS(event.target.checked)}
            />
            Insecure TLS (lab / self-signed certificates)
          </label>

          <p className="connection-result" role="status">{result}</p>
        </div>

        <footer className="modal-footer">
          <button className="btn btn-secondary" onClick={testConnection} disabled={busy}>
            {busy && <Loader2 size={14} className="spin" />}
            Test connection
          </button>
          <button className="btn btn-primary" onClick={saveConnection} disabled={busy}>
            <PlugZap size={15} /> Save connection
          </button>
        </footer>
      </div>
    </div>
  );
}

function Field({
  label,
  value,
  onChange,
}: {
  label: string;
  value: string;
  onChange: (value: string) => void;
}) {
  return (
    <label className="field">
      <span>{label}</span>
      <input value={value} onChange={(event) => onChange(event.target.value)} />
    </label>
  );
}