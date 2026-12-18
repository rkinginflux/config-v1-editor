import {
  Check,
  Database,
  Download,
  Loader2,
  RefreshCw,
  RotateCcw,
  Server,
  Trash2,
  X,
} from 'lucide-react';
import type { NodeType } from '../types';
import type { ChangeMap } from '../lib/config';

interface SidebarProps {
  mode: NodeType;
  onModeChange: (mode: NodeType) => void;
  changes: ChangeMap;
  otherChanges: ChangeMap;
  totalChanges: number;
  loading: boolean;
  statusText: string;
  statusTone: 'ok' | 'warn' | 'error' | 'idle';
  onApply: () => void;
  onRestart: () => void;
  onDiscardAll: () => void;
  onDiscardOne: (section: string, key: string) => void;
  onRefresh: () => void;
  onExport: () => void;
}

export function Sidebar({
  mode,
  onModeChange,
  changes,
  otherChanges,
  totalChanges,
  loading,
  statusText,
  statusTone,
  onApply,
  onRestart,
  onDiscardAll,
  onDiscardOne,
  onRefresh,
  onExport,
}: SidebarProps) {
  const entries = Object.entries(changes);
  const otherMode: NodeType = mode === 'meta' ? 'data' : 'meta';

  return (
    <aside className="sidebar">
      <div className="brand">
        <div className="brand-mark" aria-hidden="true">
          <Database size={20} />
        </div>
        <div>
          <h1>Config Editor</h1>
          <p>InfluxDB Enterprise v1</p>
        </div>
      </div>

      <div className="node-switch" role="tablist" aria-label="Node type">
        <button
          role="tab"
          aria-selected={mode === 'meta'}
          className={mode === 'meta' ? 'active' : ''}
          onClick={() => onModeChange('meta')}
        >
          <Server size={15} /> Meta
        </button>
        <button
          role="tab"
          aria-selected={mode === 'data'}
          className={mode === 'data' ? 'active' : ''}
          onClick={() => onModeChange('data')}
        >
          <Database size={15} /> Data
        </button>
      </div>

      <div className="changes-panel">
        <div className="panel-heading">
          <span>Staged changes</span>
          <span className={`count-badge ${totalChanges ? 'has-changes' : ''}`}>
            {totalChanges}
          </span>
        </div>

        {entries.length === 0 ? (
          <div className="empty-changes">
            <div className="empty-icon" aria-hidden="true">
              <Check size={18} />
            </div>
            <p>No staged changes for {mode} nodes.</p>
            <span>Select a setting to edit it.</span>
          </div>
        ) : (
          <ul className="change-list">
            {entries.map(([lookupKey, value]) => {
              const split = lookupKey.indexOf('.');
              const section = split < 0 ? '' : lookupKey.slice(0, split);
              const key = split < 0 ? lookupKey : lookupKey.slice(split + 1);
              return (
                <li className="change-item" key={lookupKey}>
                  <div className="change-main">
                    <span className="change-section">[{section}]</span>
                    <span className="change-key">{key}</span>
                    <span className="change-value" title={value}>
                      {value === '' ? <em>empty</em> : value}
                    </span>
                  </div>
                  <button
                    className="icon-button danger"
                    title={`Discard ${key}`}
                    aria-label={`Discard ${key}`}
                    onClick={() => onDiscardOne(section, key)}
                  >
                    <X size={14} />
                  </button>
                </li>
              );
            })}
          </ul>
        )}

        {Object.keys(otherChanges).length > 0 && (
          <div className="other-changes">
            <h3>
              {otherMode} nodes
              <span>{Object.keys(otherChanges).length} staged</span>
            </h3>
            <ul className="change-list compact">
              {Object.entries(otherChanges).map(([lookupKey, value]) => {
                const split = lookupKey.indexOf('.');
                const section = split < 0 ? '' : lookupKey.slice(0, split);
                const key = split < 0 ? lookupKey : lookupKey.slice(split + 1);
                return (
                  <li className="change-item" key={lookupKey}>
                    <div className="change-main">
                      <span className="change-section">[{section}]</span>
                      <span className="change-key">{key}</span>
                      <span className="change-value" title={value}>
                        {value === '' ? <em>empty</em> : value}
                      </span>
                    </div>
                  </li>
                );
              })}
            </ul>
          </div>
        )}
      </div>

      <div className="sidebar-actions">
        <button
          className="btn btn-primary"
          disabled={!entries.length}
          onClick={onApply}
        >
          <Check size={16} /> Apply to ConfigMap
        </button>
        <button className="btn btn-accent" onClick={onRestart}>
          <RotateCcw size={16} /> Restart pods
        </button>
        <button
          className="btn btn-danger-ghost"
          disabled={totalChanges === 0}
          onClick={onDiscardAll}
        >
          <Trash2 size={16} /> Discard all
        </button>
        <div className="button-row">
          <button className="btn btn-secondary" onClick={onRefresh} disabled={loading}>
            {loading ? <Loader2 size={15} className="spin" /> : <RefreshCw size={15} />}
            Refresh
          </button>
          <button className="btn btn-secondary" onClick={onExport}>
            <Download size={15} /> Export
          </button>
        </div>
      </div>

      <div className="status-bar">
        <span className={`status-dot ${statusTone}`} aria-hidden="true" />
        <span className="status-text">{statusText}</span>
        {loading && <Loader2 size={12} className="spin" />}
      </div>
    </aside>
  );
}