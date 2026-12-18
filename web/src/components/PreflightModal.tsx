import { useEffect } from 'react';
import { AlertTriangle, CheckCircle2, ShieldAlert, X } from 'lucide-react';
import type { PreflightResult } from '../types';

interface PreflightModalProps {
  result: PreflightResult;
  onResolve: (proceed: boolean) => void;
}

export function PreflightModal({ result, onResolve }: PreflightModalProps) {
  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') onResolve(false);
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [onResolve]);

  const summary = result.summary ?? { critical: 0, warn: 0 };

  return (
    <div
      className="modal-backdrop"
      onMouseDown={(event) => {
        if (event.target === event.currentTarget) onResolve(false);
      }}
    >
      <div className="modal" role="dialog" aria-modal="true" aria-label="Apply preflight">
        <header className="modal-header">
          <div>
            <h2>Apply preflight</h2>
            <p>Review validation findings before writing the ConfigMap.</p>
          </div>
          <button className="icon-button" onClick={() => onResolve(false)} aria-label="Cancel">
            <X size={17} />
          </button>
        </header>

        <div className="modal-body">
          <div className="preflight-summary">
            <span>
              Validated <strong>{result.validated}</strong>
            </span>
            <span className="critical">
              <ShieldAlert size={14} /> {summary.critical} critical
            </span>
            <span className="warn">
              <AlertTriangle size={14} /> {summary.warn} warning{summary.warn === 1 ? '' : 's'}
            </span>
          </div>

          <div className="findings-list">
            {result.findings.length === 0 ? (
              <div className="finding-item success">
                <CheckCircle2 size={15} /> No findings. Safe to proceed.
              </div>
            ) : (
              result.findings.map((finding, index) => (
                <div
                  className={`finding-item ${finding.severity === 'critical' ? 'critical' : 'warn'}`}
                  key={`${finding.code}-${finding.section}-${finding.key}-${index}`}
                >
                  <span className="finding-code">{finding.code || 'FINDING'}</span>
                  <span className="finding-severity">[{finding.severity}]</span>
                  <span>{finding.message}</span>
                </div>
              ))
            )}
          </div>
        </div>

        <footer className="modal-footer">
          <button className="btn btn-secondary" onClick={() => onResolve(false)}>
            Cancel apply
          </button>
          <button className="btn btn-primary" onClick={() => onResolve(true)}>
            Proceed with apply
          </button>
        </footer>
      </div>
    </div>
  );
}