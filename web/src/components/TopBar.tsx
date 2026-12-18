import {
  AlertTriangle,
  Cable,
  Moon,
  Search,
  Sun,
} from 'lucide-react';
import type { ConnectionStatus } from '../types';

interface TopBarProps {
  connection: ConnectionStatus | null;
  search: string;
  onSearch: (value: string) => void;
  view: 'basic' | 'advanced';
  onViewChange: (view: 'basic' | 'advanced') => void;
  highImpactOnly: boolean;
  onHighImpactOnly: (value: boolean) => void;
  resultCount: number;
  theme: 'dark' | 'light';
  onToggleTheme: () => void;
  onOpenConnection: () => void;
}

export function TopBar({
  connection,
  search,
  onSearch,
  view,
  onViewChange,
  highImpactOnly,
  onHighImpactOnly,
  resultCount,
  theme,
  onToggleTheme,
  onOpenConnection,
}: TopBarProps) {
  const connected = !!connection?.configured && !!connection?.connected;
  const mode = connection?.mode ?? 'in-cluster';
  const label = !connection?.configured
    ? 'Not configured'
    : connected
      ? `${mode}${connection.context ? ` · ${connection.context}` : ''}`
      : 'Disconnected';

  return (
    <header className="topbar">
      <div className="topbar-title">
        <div>
          <h2>Configuration</h2>
          <p>Review, stage and apply cluster settings</p>
        </div>
        <button
          className={`connection-chip ${connected ? 'ok' : 'err'}`}
          onClick={onOpenConnection}
          title="Configure cluster connection"
        >
          <Cable size={13} />
          <span>{label}</span>
        </button>
      </div>

      <div className="topbar-controls">
        <label className="search-box">
          <Search size={15} />
          <input
            type="search"
            value={search}
            placeholder="Search settings, descriptions, env vars…"
            onChange={(event) => onSearch(event.target.value)}
            aria-label="Search settings"
          />
          <kbd>/</kbd>
        </label>

        <div className="segmented" role="group" aria-label="View mode">
          <button
            className={view === 'basic' ? 'active' : ''}
            onClick={() => onViewChange('basic')}
          >
            Basic
          </button>
          <button
            className={view === 'advanced' ? 'active' : ''}
            onClick={() => onViewChange('advanced')}
          >
            Advanced
          </button>
        </div>

        <label className={`filter-chip ${highImpactOnly ? 'active' : ''}`}>
          <input
            type="checkbox"
            checked={highImpactOnly}
            onChange={(event) => onHighImpactOnly(event.target.checked)}
          />
          <AlertTriangle size={13} />
          High impact
        </label>

        <span className="result-count">{resultCount} shown</span>

        <button
          className="icon-button"
          onClick={onToggleTheme}
          title={`Switch to ${theme === 'dark' ? 'light' : 'dark'} theme`}
          aria-label="Toggle color theme"
        >
          {theme === 'dark' ? <Sun size={16} /> : <Moon size={16} />}
        </button>
      </div>
    </header>
  );
}