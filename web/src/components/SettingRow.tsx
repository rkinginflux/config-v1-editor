import { useRef, useState } from 'react';
import { AlertTriangle, Check, Pencil, X } from 'lucide-react';
import type { SchemaSetting } from '../types';
import { changeKey, type DisplaySetting } from '../lib/config';

interface SettingRowProps {
  setting: DisplaySetting;
  doc?: SchemaSetting;
  value: string;
  changed: boolean;
  onCommit: (section: string, key: string, value: string) => void;
}

export function SettingRow({
  setting,
  doc,
  value,
  changed,
  onCommit,
}: SettingRowProps) {
  const [editing, setEditing] = useState(false);
  const [draft, setDraft] = useState(value);
  const cancelled = useRef(false);
  const lookupKey = changeKey(setting.section, setting.key);
  const isBool = doc?.type === 'bool' || doc?.type === 'boolean';

  function beginEdit() {
    cancelled.current = false;
    setDraft(value);
    setEditing(true);
  }

  function commit(nextValue = draft) {
    if (!editing) return;
    setEditing(false);
    if (!cancelled.current) onCommit(setting.section, setting.key, nextValue);
  }

  function cancel() {
    cancelled.current = true;
    setEditing(false);
  }

  return (
    <div
      className={`setting-row ${changed ? 'changed' : ''} ${editing ? 'editing' : ''}`}
      data-key={lookupKey}
      onClick={() => {
        if (!editing) beginEdit();
      }}
    >
      <div className="setting-label">
        <div className="setting-name">
          <code>{setting.key}</code>
          {changed && <span className="badge edited">edited</span>}
          {setting.inherited && !changed && (
            <span className="badge inherited">default</span>
          )}
          {doc?.highImpact && (
            <span className="badge high-impact" title="High-impact setting">
              <AlertTriangle size={10} /> high impact
            </span>
          )}
        </div>
        <div className="setting-meta">
          {doc?.default !== undefined && doc.default !== '' && (
            <span>default: {doc.default}</span>
          )}
          {doc?.env && <span className="env-var">${doc.env}</span>}
          {doc?.type && <span>{doc.type}</span>}
        </div>
      </div>

      <div className="setting-description">
        {doc?.description || 'No description available for this setting.'}
      </div>

      <div className="setting-control" onClick={(event) => event.stopPropagation()}>
        {editing ? (
          isBool ? (
            <select
              className="edit-input"
              autoFocus
              value={draft === 'true' ? 'true' : 'false'}
              onChange={(event) => {
                const next = event.target.value;
                setDraft(next);
                setEditing(false);
                onCommit(setting.section, setting.key, next);
              }}
              onKeyDown={(event) => {
                if (event.key === 'Escape') cancel();
              }}
            >
              <option value="true">true</option>
              <option value="false">false</option>
            </select>
          ) : (
            <input
              className="edit-input"
              autoFocus
              value={draft}
              onChange={(event) => setDraft(event.target.value)}
              onBlur={() => commit()}
              onKeyDown={(event) => {
                if (event.key === 'Enter') {
                  event.preventDefault();
                  commit();
                } else if (event.key === 'Escape') {
                  event.preventDefault();
                  cancel();
                }
              }}
            />
          )
        ) : (
          <button
            className={`setting-value ${setting.inherited && !changed ? 'is-default' : ''}`}
            onClick={beginEdit}
            title="Click to edit"
          >
            <span>{value === '' ? <em className="muted">empty</em> : value}</span>
            <Pencil size={12} className="edit-icon" />
          </button>
        )}
      </div>

      {changed && !editing && (
        <span className="changed-indicator" title="Staged change">
          <Check size={12} />
        </span>
      )}
      {editing && (
        <button
          className="cancel-edit"
          onMouseDown={(event) => {
            event.preventDefault();
            cancel();
          }}
          onClick={(event) => event.stopPropagation()}
          title="Cancel edit"
        >
          <X size={13} />
        </button>
      )}
    </div>
  );
}