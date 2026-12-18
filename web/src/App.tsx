import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { AlertCircle, FileSearch, RefreshCw } from 'lucide-react';
import { api } from './api';
import { ConnectionModal } from './components/ConnectionModal';
import { LicenseCard } from './components/LicenseCard';
import { PreflightModal } from './components/PreflightModal';
import { SectionCard } from './components/SectionCard';
import { Sidebar } from './components/Sidebar';
import { Toasts, useToasts } from './components/Toasts';
import { TopBar } from './components/TopBar';
import { errorMessage, useConfigEditor } from './hooks/useConfigEditor';
import {
  buildDisplaySections,
  countSettings,
  effectiveChanges,
  filterSections,
} from './lib/config';
import type {
  ConnectionStatus,
  LicenseResponse,
  NodeType,
  PreflightResult,
} from './types';

type Theme = 'dark' | 'light';

export default function App() {
  const { toasts, notify, dismiss } = useToasts();
  const [preflight, setPreflight] = useState<PreflightResult | null>(null);
  const preflightResolver = useRef<((proceed: boolean) => void) | null>(null);

  const reviewPreflight = useCallback(
    (result: PreflightResult) =>
      new Promise<boolean>((resolve) => {
        preflightResolver.current = resolve;
        setPreflight(result);
      }),
    [],
  );

  const resolvePreflight = useCallback((proceed: boolean) => {
    setPreflight(null);
    const resolve = preflightResolver.current;
    preflightResolver.current = null;
    resolve?.(proceed);
  }, []);

  const editor = useConfigEditor(notify, reviewPreflight);
  const { state, refresh, stageValue, discardOne, discardAll, applyChanges, restart } = editor;

  const [mode, setMode] = useState<NodeType>('meta');
  const [view, setView] = useState<'basic' | 'advanced'>('basic');
  const [search, setSearch] = useState('');
  const [highImpactOnly, setHighImpactOnly] = useState(false);
  const [connection, setConnection] = useState<ConnectionStatus | null>(null);
  const [license, setLicense] = useState<LicenseResponse | null>(null);
  const [licenseError, setLicenseError] = useState<string | null>(null);
  const [connectionOpen, setConnectionOpen] = useState(false);
  const [theme, setTheme] = useState<Theme>(() =>
    document.documentElement.dataset.theme === 'light' ? 'light' : 'dark',
  );

  const loadConnection = useCallback(async () => {
    try {
      setConnection(await api.getConnectionStatus());
    } catch {
      setConnection(null);
    }
  }, []);

  const loadLicense = useCallback(async () => {
    try {
      const response = await api.getLicense();
      setLicense(response);
      setLicenseError(null);
    } catch (error) {
      setLicense(null);
      setLicenseError(errorMessage(error));
    }
  }, []);

  useEffect(() => {
    void loadConnection();
    void loadLicense();
    void refresh();
  }, [loadConnection, loadLicense, refresh]);

  useEffect(() => {
    const timer = window.setInterval(() => {
      void refresh({ silent: true });
      void loadLicense();
      void loadConnection();
    }, 30000);
    return () => window.clearInterval(timer);
  }, [loadConnection, loadLicense, refresh]);

  useEffect(() => {
    document.documentElement.dataset.theme = theme;
    try {
      localStorage.setItem('config-v1-theme', theme);
    } catch {
      /* storage unavailable */
    }
  }, [theme]);

  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      const target = event.target as HTMLElement | null;
      const tag = target?.tagName ?? '';
      if (event.key === '/' && !['INPUT', 'TEXTAREA', 'SELECT'].includes(tag)) {
        event.preventDefault();
        document.querySelector<HTMLInputElement>('.search-box input')?.focus();
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, []);

  const node = state.nodes[mode];
  const otherMode: NodeType = mode === 'meta' ? 'data' : 'meta';
  const changes = useMemo(() => effectiveChanges(node), [node]);
  const otherChanges = useMemo(
    () => effectiveChanges(state.nodes[otherMode]),
    [state.nodes, otherMode],
  );
  const totalChanges =
    Object.keys(effectiveChanges(state.nodes.meta)).length +
    Object.keys(effectiveChanges(state.nodes.data)).length;

  const displaySections = useMemo(() => buildDisplaySections(node), [node]);
  const filteredSections = useMemo(
    () => filterSections(node, { search, view, highImpactOnly }),
    [node, search, view, highImpactOnly],
  );
  const resultCount = countSettings(filteredSections);

  const statusTone: 'ok' | 'warn' | 'error' | 'idle' = state.error
    ? 'error'
    : totalChanges > 0
      ? 'warn'
      : connection?.connected
        ? 'ok'
        : 'idle';
  const statusText = state.error
    ? `API error: ${state.error}`
    : !connection?.configured
      ? 'Connection not configured'
      : state.loading
        ? 'Refreshing from cluster…'
        : totalChanges > 0
          ? `${totalChanges} staged change${totalChanges === 1 ? '' : 's'}`
          : 'Connected and up to date';

  const handleExport = useCallback(() => {
    const payload = editor.exportPayload();
    const blob = new Blob([JSON.stringify(payload, null, 2)], { type: 'application/json' });
    const url = URL.createObjectURL(blob);
    const anchor = document.createElement('a');
    anchor.href = url;
    anchor.download = `config-v1-pending-${new Date().toISOString().replace(/[:.]/g, '-')}.json`;
    document.body.appendChild(anchor);
    anchor.click();
    anchor.remove();
    URL.revokeObjectURL(url);
    notify('success', 'Exported staged changes as JSON.');
  }, [editor, notify]);

  const handleRestart = useCallback(() => {
    if (
      window.confirm(
        `Restart ${mode} node pods? This can briefly interrupt traffic to the cluster.`,
      )
    ) {
      void restart(mode);
    }
  }, [mode, restart]);

  return (
    <div className="app-shell">
      <Sidebar
        mode={mode}
        onModeChange={setMode}
        changes={changes}
        otherChanges={otherChanges}
        totalChanges={totalChanges}
        loading={state.loading}
        statusText={statusText}
        statusTone={statusTone}
        onApply={() => void applyChanges(mode)}
        onRestart={handleRestart}
        onDiscardAll={() => void discardAll()}
        onDiscardOne={(section, key) => void discardOne(mode, section, key)}
        onRefresh={() => void refresh()}
        onExport={handleExport}
      />

      <main className="main-panel">
        <TopBar
          connection={connection}
          search={search}
          onSearch={setSearch}
          view={view}
          onViewChange={setView}
          highImpactOnly={highImpactOnly}
          onHighImpactOnly={setHighImpactOnly}
          resultCount={resultCount}
          theme={theme}
          onToggleTheme={() => setTheme((current) => (current === 'dark' ? 'light' : 'dark'))}
          onOpenConnection={() => setConnectionOpen(true)}
        />

        <LicenseCard
          license={license?.license}
          secret={license?.secret}
          error={licenseError}
        />

        <div className="content-area">
          {state.loading && !state.loaded ? (
            <div className="loading-state">
              <RefreshCw size={22} className="spin" />
              <p>Loading configuration from cluster…</p>
            </div>
          ) : state.error && !state.loaded ? (
            <div className="error-state">
              <AlertCircle size={28} />
              <h3>Unable to load configuration</h3>
              <p>{state.error}</p>
              <button className="btn btn-secondary" onClick={() => void refresh()}>
                <RefreshCw size={15} /> Try again
              </button>
            </div>
          ) : filteredSections.length === 0 ? (
            <div className="empty-result">
              <FileSearch size={28} />
              <h3>{displaySections.length ? 'No settings match' : 'No configuration found'}</h3>
              <p>
                {displaySections.length
                  ? 'Try a different search term or switch to Advanced view.'
                  : 'Check the connection settings and refresh from the cluster.'}
              </p>
              {displaySections.length > 0 && (
                <button
                  className="btn btn-secondary"
                  onClick={() => {
                    setSearch('');
                    setView('advanced');
                    setHighImpactOnly(false);
                  }}
                >
                  Clear filters
                </button>
              )}
            </div>
          ) : (
            filteredSections.map((section) => (
              <SectionCard
                key={section.name}
                section={section}
                node={node}
                changes={changes}
                onCommit={(sectionName, key, value) =>
                  stageValue(mode, sectionName, key, value)
                }
              />
            ))
          )}
        </div>
      </main>

      <ConnectionModal
        open={connectionOpen}
        status={connection}
        onClose={() => setConnectionOpen(false)}
        onSaved={() => {
          void loadConnection();
          void refresh({ silent: true });
        }}
        notify={notify}
      />

      {preflight && <PreflightModal result={preflight} onResolve={resolvePreflight} />}
      <Toasts toasts={toasts} onDismiss={dismiss} />
    </div>
  );
}