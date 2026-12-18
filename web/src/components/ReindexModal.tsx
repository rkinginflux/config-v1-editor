import { useCallback, useEffect, useState } from 'react';
import {
  AlertCircle,
  AlertTriangle,
  CheckCircle2,
  Copy,
  ExternalLink,
  Info,
  RefreshCw,
  Wrench,
  X,
} from 'lucide-react';
import { api } from '../api';
import { errorMessage } from '../hooks/useConfigEditor';
import {
  maintenanceCommands,
  maintenancePodYaml,
  podWatchCommand,
  reindexConfigSnippet,
  reindexSettings,
  scaleDownCommand,
  scaleUpCommand,
  verifyInspectCommand,
} from '../lib/reindex';
import type { ReindexJob, ReindexStatus, ToastKind } from '../types';

interface ReindexModalProps {
  open: boolean;
  onClose: () => void;
  onOpenDataConfig: () => void;
  notify: (kind: ToastKind, text: string) => void;
}

async function copyToClipboard(text: string): Promise<boolean> {
  try {
    if (navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(text);
      return true;
    }
  } catch {
    /* fall through to the textarea approach */
  }
  try {
    const area = document.createElement('textarea');
    area.value = text;
    area.style.position = 'fixed';
    area.style.opacity = '0';
    document.body.appendChild(area);
    area.select();
    const copied = document.execCommand('copy');
    area.remove();
    return copied;
  } catch {
    return false;
  }
}

function CodeBlock({
  code,
  onCopy,
}: {
  code: string;
  onCopy: (text: string) => void;
}) {
  return (
    <div className="code-block">
      <button className="copy-button" onClick={() => onCopy(code)} title="Copy to clipboard">
        <Copy size={13} /> Copy
      </button>
      <pre>
        <code>{code}</code>
      </pre>
    </div>
  );
}

function Step({
  number,
  title,
  children,
}: {
  number: number;
  title: string;
  children: React.ReactNode;
}) {
  return (
    <section className="reindex-step">
      <div className="step-heading">
        <span className="step-number">{number}</span>
        <h3>{title}</h3>
      </div>
      <div className="step-body">{children}</div>
    </section>
  );
}

function CheckIcon({ status }: { status: string }) {
  if (status === 'ok') return <CheckCircle2 size={16} className="check-ok" />;
  if (status === 'error') return <AlertCircle size={16} className="check-error" />;
  if (status === 'info') return <Info size={16} className="check-info" />;
  return <AlertTriangle size={16} className="check-warn" />;
}

export function ReindexModal({
  open,
  onClose,
  onOpenDataConfig,
  notify,
}: ReindexModalProps) {
  const [status, setStatus] = useState<ReindexStatus | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [job, setJob] = useState<ReindexJob | null>(null);
  const [confirmation, setConfirmation] = useState('');
  const [cleanIndexes, setCleanIndexes] = useState(true);
  const [starting, setStarting] = useState(false);

  const load = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      setStatus(await api.getReindexStatus());
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    if (open) void load();
  }, [open, load]);

  useEffect(() => {
    if (!open) return;
    let cancelled = false;
    const poll = async () => {
      try {
        const next = await api.getReindexJob();
        if (!cancelled) setJob(next);
      } catch {
        /* keep the last known job state */
      }
    };
    void poll();
    const timer = window.setInterval(() => void poll(), 2000);
    return () => {
      cancelled = true;
      window.clearInterval(timer);
    };
  }, [open]);

  const jobState = job?.state;
  useEffect(() => {
    if (jobState === 'succeeded' || jobState === 'failed') void load();
  }, [jobState, load]);

  useEffect(() => {
    if (!open) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') onClose();
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [open, onClose]);

  if (!open) return null;

  const settings = status ? reindexSettings(status) : [];
  const finalStep = (status?.nodes.length ?? 0) + 3;
  const isRunning = job?.state === 'running';

  async function startReindex() {
    if (confirmation.trim() !== 'REINDEX') return;
    setStarting(true);
    try {
      const result = await api.runReindex({ confirmation: 'REINDEX', cleanIndexes });
      setJob(result.job);
      setConfirmation('');
      notify('success', 'Reindex job started.');
    } catch (err) {
      notify('error', errorMessage(err));
    } finally {
      setStarting(false);
    }
  }

  function handleCopy(text: string) {
    void copyToClipboard(text).then((ok) => {
      if (ok) notify('success', 'Copied to clipboard.');
      else notify('error', 'Could not copy to clipboard.');
    });
  }

  return (
    <div
      className="modal-backdrop"
      onMouseDown={(event) => {
        if (event.target === event.currentTarget) onClose();
      }}
    >
      <div
        className="modal reindex-modal"
        role="dialog"
        aria-modal="true"
        aria-label="Reindex data nodes"
      >
        <header className="modal-header">
          <div>
            <h2>
              <Wrench size={17} /> Reindex data nodes
            </h2>
            <p>Live preflight and a generated maintenance runbook for this cluster.</p>
          </div>
          <div className="modal-header-actions">
            <button className="btn btn-secondary" onClick={() => void load()} disabled={loading}>
              <RefreshCw size={14} className={loading ? 'spin' : ''} /> Refresh
            </button>
            <button className="icon-button" onClick={onClose} aria-label="Close">
              <X size={17} />
            </button>
          </div>
        </header>

        <div className="modal-body reindex-body">
          <div className="reindex-warning">
            <AlertTriangle size={18} />
            <div>
              <strong>Destructive maintenance — confirmation required</strong>
              <p>
                Reindexing stops all data pods, can delete index data, and interrupts reads
                and writes. The runbook below is generated for review; the Reindex button
                executes it only after you type <code>REINDEX</code>.
              </p>
            </div>
          </div>

          {loading && !status && (
            <div className="loading-state">
              <RefreshCw size={22} className="spin" />
              <p>Inspecting the data StatefulSet and PVCs…</p>
            </div>
          )}

          {error && (
            <div className="error-state">
              <AlertCircle size={26} />
              <h3>Unable to build reindex plan</h3>
              <p>{error}</p>
              <button className="btn btn-secondary" onClick={() => void load()}>
                <RefreshCw size={14} /> Try again
              </button>
            </div>
          )}

          {status && (
            <>
              <section className="reindex-run-panel">
                <div className="run-panel-header">
                  <div>
                    <h3>Run reindex</h3>
                    <p>
                      Stops all data pods, rebuilds TSI for each PVC, then restores{' '}
                      {status.replicas} replica(s). Keep the Config Editor backend running
                      until the job completes; job state is held in memory.
                    </p>
                  </div>
                  {isRunning && (
                    <span className="job-badge running">
                      <RefreshCw size={13} className="spin" /> Running
                    </span>
                  )}
                </div>

                {!isRunning && (
                  <>
                    <label className="checkbox-row">
                      <input
                        type="checkbox"
                        checked={cleanIndexes}
                        disabled={starting}
                        onChange={(event) => setCleanIndexes(event.target.checked)}
                      />
                      <span>
                        Remove old <code>_series</code> and <code>index</code> directories
                        before rebuilding (required when converting from in-memory indexes)
                      </span>
                    </label>
                    <div className="run-panel-actions">
                      <label className="field compact">
                        <span>Type REINDEX to confirm</span>
                        <input
                          value={confirmation}
                          disabled={starting}
                          onChange={(event) => setConfirmation(event.target.value)}
                          placeholder="REINDEX"
                          autoComplete="off"
                        />
                      </label>
                      <button
                        className="btn btn-primary"
                        disabled={confirmation.trim() !== 'REINDEX' || starting}
                        onClick={() => void startReindex()}
                      >
                        {starting ? (
                          <RefreshCw size={14} className="spin" />
                        ) : (
                          <Wrench size={14} />
                        )}
                        {starting ? 'Starting…' : 'Reindex'}
                      </button>
                    </div>
                  </>
                )}
              </section>

              {job && (
                <section className={`reindex-job ${job.state}`} aria-live="polite">
                  <div className="job-header">
                    <strong>
                      {job.state === 'running'
                        ? 'Reindex in progress'
                        : job.state === 'succeeded'
                          ? 'Reindex completed'
                          : 'Reindex failed'}
                    </strong>
                    <code>{job.phase}</code>
                  </div>
                  <p>{job.message}</p>
                  {job.error && <p className="job-error">{job.error}</p>}
                  <div className="job-nodes">
                    {job.nodes.map((node) => (
                      <div className="job-node" key={node.ordinal}>
                        <div className="job-node-header">
                          <strong>{node.podName || `Data node ${node.ordinal}`}</strong>
                          <span className={`job-state ${node.state}`}>{node.state}</span>
                        </div>
                        <p>{node.message}</p>
                        {node.logs && <pre className="job-logs">{node.logs}</pre>}
                      </div>
                    ))}
                  </div>
                </section>
              )}

              <div className="reindex-summary">
                <div>
                  <span>Namespace</span>
                  <strong>{status.namespace}</strong>
                </div>
                <div>
                  <span>StatefulSet</span>
                  <strong>{status.statefulSet}</strong>
                </div>
                <div>
                  <span>Replicas</span>
                  <strong>
                    {status.readyReplicas}/{status.replicas} ready
                  </strong>
                </div>
                <div>
                  <span>Image</span>
                  <strong title={status.image}>{status.image || 'unknown'}</strong>
                </div>
                <div>
                  <span>Data directory</span>
                  <strong>{status.dataDir}</strong>
                </div>
                <div>
                  <span>Volume mount</span>
                  <strong>{status.volumeMountPath}</strong>
                </div>
              </div>

              <section className="reindex-section">
                <h3>Preflight checks</h3>
                <div className="reindex-checks">
                  {status.checks.map((check) => (
                    <div className={`reindex-check ${check.status}`} key={check.id}>
                      <CheckIcon status={check.status} />
                      <div>
                        <strong>{check.label}</strong>
                        <p>{check.detail}</p>
                      </div>
                    </div>
                  ))}
                </div>
              </section>

              <section className="reindex-section">
                <h3>Data nodes and PVCs</h3>
                <div className="reindex-nodes">
                  {status.nodes.map((node) => (
                    <div className="reindex-node" key={node.ordinal}>
                      <div className="node-title">
                        <strong>{node.podName}</strong>
                        <span className={node.ready ? 'node-ready' : 'node-not-ready'}>
                          {node.ready ? 'Ready' : node.phase}
                        </span>
                      </div>
                      <div className="node-detail">
                        <span>node: {node.node || 'unscheduled'}</span>
                        <span className={node.pvcFound ? '' : 'node-not-ready'}>
                          pvc: {node.pvc || 'not found'}
                        </span>
                      </div>
                    </div>
                  ))}
                </div>
              </section>

              <section className="reindex-section">
                <h3>Maintenance runbook</h3>
                <div className="reindex-steps">
                  <Step number={1} title="Stage the data configuration">
                    <p>
                      Review these settings and stage them in the Data config editor. Existing
                      values are preserved in the snippet; <code>index-version</code> must be{' '}
                      <code>tsi1</code> for a TSI rebuild.
                    </p>
                    <div className="reindex-settings">
                      {settings.map((setting) => (
                        <div className={`reindex-setting ${setting.state}`} key={setting.key}>
                          <code>{setting.key}</code>
                          <span>{setting.current || 'not set'}</span>
                          <span>→ {setting.desired}</span>
                        </div>
                      ))}
                    </div>
                    <CodeBlock code={reindexConfigSnippet(status)} onCopy={handleCopy} />
                    <p>
                      Verify the reindex tool is present before scaling down:
                    </p>
                    {status.nodes.map((node) => (
                      <CodeBlock
                        key={node.ordinal}
                        code={verifyInspectCommand(status, node)}
                        onCopy={handleCopy}
                      />
                    ))}
                    <button className="btn btn-secondary" onClick={onOpenDataConfig}>
                      Open Data config editor
                    </button>
                  </Step>

                  <Step number={2} title="Scale data nodes down">
                    <p className="step-warning">
                      This stops every data pod and interrupts reads and writes. Confirm the
                      maintenance window before running it.
                    </p>
                    <CodeBlock code={scaleDownCommand(status)} onCopy={handleCopy} />
                    <CodeBlock code={podWatchCommand(status)} onCopy={handleCopy} />
                  </Step>

                  {status.nodes.map((node, index) => (
                    <Step
                      key={node.ordinal}
                      number={index + 3}
                      title={`Reindex ${node.podName}`}
                    >
                      <p>
                        Save the manifest as{' '}
                        <code>influx-maintenance-{node.ordinal}.yaml</code>, apply it, wait for
                        the build to finish, then delete the maintenance pod. Do not run two
                        maintenance pods at the same time.
                      </p>
                      {!node.pvcFound && (
                        <p className="step-warning">
                          No PVC was matched for this ordinal. Resolve the PVC before applying
                          the manifest.
                        </p>
                      )}
                      <CodeBlock
                        code={maintenancePodYaml(status, node)}
                        onCopy={handleCopy}
                      />
                      <CodeBlock
                        code={maintenanceCommands(status, node)}
                        onCopy={handleCopy}
                      />
                    </Step>
                  ))}

                  <Step number={finalStep} title="Scale data nodes back up">
                    <p>
                      Run this only after every maintenance pod has completed and been deleted.
                    </p>
                    <CodeBlock code={scaleUpCommand(status)} onCopy={handleCopy} />
                    <p>
                      Wait for all data pods to become Ready and confirm hinted handoff has
                      drained before starting another maintenance cycle.
                    </p>
                  </Step>
                </div>
              </section>

              <section className="reindex-section reindex-notes">
                <h3>Notes from reviewing the drafts</h3>
                <ul>
                  <li>
                    The prose guide says one node at a time; the Kubernetes guide scales the
                    whole StatefulSet to zero. This runbook follows the Kubernetes guide and
                    treats it as full-outage maintenance.
                  </li>
                  <li>
                    This image runs as root. The draft's UID/GID 999 chown step is intentionally
                    omitted so ownership is not changed to an unrelated user.
                  </li>
                  <li>
                    <code>buildtsi</code> skips shards that already have valid TSI indexes.
                  </li>
                  <li>
                    The source instructions delete old <code>_series</code> and{' '}
                    <code>index</code> directories. Those commands are included only as
                    commented lines in the manifests; review backups before enabling them.
                  </li>
                  <li>
                    Verify <code>influx_inspect</code> exists in the image before scaling down.
                  </li>
                </ul>
                <div className="source-links">
                  <a
                    href="https://github.com/rkinginflux/reindex_v1_enterprise/blob/main/instructions.md"
                    target="_blank"
                    rel="noreferrer"
                  >
                    Reindex instructions <ExternalLink size={12} />
                  </a>
                  <a
                    href="https://github.com/rkinginflux/v1_reindex_kubernetes/blob/main/influxdb-reindex-guide.md"
                    target="_blank"
                    rel="noreferrer"
                  >
                    Kubernetes guide <ExternalLink size={12} />
                  </a>
                </div>
              </section>
            </>
          )}
        </div>
      </div>
    </div>
  );
}