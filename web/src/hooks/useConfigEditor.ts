import { useCallback, useMemo, useReducer, useRef } from 'react';
import { api } from '../api';
import type {
  ConfigResponse,
  NodeType,
  PendingResponse,
  PreflightResult,
  ToastKind,
} from '../types';
import {
  baselineFromSections,
  changeKey,
  effectiveChanges,
  indexSchema,
  parseRawConfig,
  pendingFromResponse,
  referenceValue,
  splitChangeKey,
  type ChangeMap,
  type NodeConfigData,
} from '../lib/config';

const hasOwn = (obj: object, key: string) =>
  Object.prototype.hasOwnProperty.call(obj, key);

function emptyNode(): NodeConfigData {
  return {
    sections: [],
    baseline: {},
    schema: {},
    pending: {},
    drafts: {},
  };
}

interface EditorState {
  nodes: Record<NodeType, NodeConfigData>;
  loading: boolean;
  loaded: boolean;
  error: string | null;
}

type Action =
  | { type: 'load/start' }
  | {
      type: 'load/success';
      payload: {
        meta: ConfigResponse;
        data: ConfigResponse;
        pending: PendingResponse;
      };
    }
  | { type: 'load/error'; message: string }
  | { type: 'draft/set'; mode: NodeType; key: string; value: string }
  | { type: 'draft/remove'; mode: NodeType; key: string }
  | { type: 'pending/remove'; mode: NodeType; key: string }
  | { type: 'mode/reset'; mode: NodeType }
  | { type: 'all/reset' };

const initialState: EditorState = {
  nodes: { meta: emptyNode(), data: emptyNode() },
  loading: true,
  loaded: false,
  error: null,
};

function nodeFromResponse(
  response: ConfigResponse,
  pending: ChangeMap,
  drafts: ChangeMap,
): NodeConfigData {
  const sections = parseRawConfig(response.raw ?? '');
  return {
    sections,
    baseline: baselineFromSections(sections),
    schema: indexSchema(response.schema ?? []),
    pending,
    drafts,
  };
}

function withoutKey(map: ChangeMap, key: string): ChangeMap {
  if (!hasOwn(map, key)) return map;
  const next = { ...map };
  delete next[key];
  return next;
}

function reducer(state: EditorState, action: Action): EditorState {
  switch (action.type) {
    case 'load/start':
      return { ...state, loading: true, error: null };
    case 'load/success': {
      const pending = action.payload.pending.changes ?? [];
      return {
        nodes: {
          meta: nodeFromResponse(
            action.payload.meta,
            pendingFromResponse(pending, 'meta'),
            state.nodes.meta.drafts,
          ),
          data: nodeFromResponse(
            action.payload.data,
            pendingFromResponse(pending, 'data'),
            state.nodes.data.drafts,
          ),
        },
        loading: false,
        loaded: true,
        error: null,
      };
    }
    case 'load/error':
      return { ...state, loading: false, error: action.message };
    case 'draft/set': {
      const node = state.nodes[action.mode];
      return {
        ...state,
        nodes: {
          ...state.nodes,
          [action.mode]: {
            ...node,
            drafts: { ...node.drafts, [action.key]: action.value },
          },
        },
      };
    }
    case 'draft/remove': {
      const node = state.nodes[action.mode];
      return {
        ...state,
        nodes: {
          ...state.nodes,
          [action.mode]: { ...node, drafts: withoutKey(node.drafts, action.key) },
        },
      };
    }
    case 'pending/remove': {
      const node = state.nodes[action.mode];
      return {
        ...state,
        nodes: {
          ...state.nodes,
          [action.mode]: {
            ...node,
            pending: withoutKey(node.pending, action.key),
          },
        },
      };
    }
    case 'mode/reset': {
      const node = state.nodes[action.mode];
      return {
        ...state,
        nodes: {
          ...state.nodes,
          [action.mode]: { ...node, drafts: {}, pending: {} },
        },
      };
    }
    case 'all/reset':
      return {
        ...state,
        nodes: {
          meta: { ...state.nodes.meta, drafts: {}, pending: {} },
          data: { ...state.nodes.data, drafts: {}, pending: {} },
        },
      };
    default:
      return state;
  }
}

export function errorMessage(error: unknown): string {
  if (error instanceof Error) return error.message;
  return String(error);
}

export interface EditorController {
  state: EditorState;
  refresh: (options?: { silent?: boolean }) => Promise<void>;
  stageValue: (mode: NodeType, section: string, key: string, value: string) => void;
  discardOne: (mode: NodeType, section: string, key: string) => Promise<void>;
  discardAll: () => Promise<void>;
  applyChanges: (mode: NodeType) => Promise<void>;
  restart: (mode: NodeType) => Promise<void>;
  exportPayload: () => Record<string, unknown>;
  changesFor: (mode: NodeType) => ChangeMap;
}

export function useConfigEditor(
  notify: (kind: ToastKind, text: string) => void,
  reviewPreflight: (result: PreflightResult) => Promise<boolean>,
): EditorController {
  const [state, dispatch] = useReducer(reducer, initialState);
  const stateRef = useRef(state);
  stateRef.current = state;

  const refresh = useCallback(
    async (options?: { silent?: boolean }) => {
      if (!options?.silent) dispatch({ type: 'load/start' });
      try {
        const [meta, data, pending] = await Promise.all([
          api.getConfig('meta'),
          api.getConfig('data'),
          api.getPending(),
        ]);
        dispatch({ type: 'load/success', payload: { meta, data, pending } });
      } catch (error) {
        const message = errorMessage(error);
        dispatch({ type: 'load/error', message });
        if (!options?.silent) notify('error', `Failed to load configuration: ${message}`);
      }
    },
    [notify],
  );

  const stageValue = useCallback(
    (mode: NodeType, section: string, key: string, value: string) => {
      const node = stateRef.current.nodes[mode];
      const lookupKey = changeKey(section, key);
      const reference = referenceValue(node, lookupKey);

      if (reference !== undefined && reference === value) {
        dispatch({ type: 'draft/remove', mode, key: lookupKey });
        if (hasOwn(node.pending, lookupKey)) {
          void api
            .discardChange(mode, section, key)
            .then(() => dispatch({ type: 'pending/remove', mode, key: lookupKey }))
            .catch((error) =>
              notify('error', `Failed to discard staged value: ${errorMessage(error)}`),
            );
        }
        return;
      }

      dispatch({ type: 'draft/set', mode, key: lookupKey, value });
    },
    [notify],
  );

  const discardOne = useCallback(
    async (mode: NodeType, section: string, key: string) => {
      const node = stateRef.current.nodes[mode];
      const lookupKey = changeKey(section, key);
      dispatch({ type: 'draft/remove', mode, key: lookupKey });
      if (!hasOwn(node.pending, lookupKey)) return;

      try {
        await api.discardChange(mode, section, key);
        dispatch({ type: 'pending/remove', mode, key: lookupKey });
      } catch (error) {
        notify('error', `Failed to discard change: ${errorMessage(error)}`);
        await refresh({ silent: true });
      }
    },
    [notify, refresh],
  );

  const discardAll = useCallback(async () => {
    try {
      await api.discardAll();
      dispatch({ type: 'all/reset' });
      notify('success', 'All staged changes discarded.');
    } catch (error) {
      notify('error', `Discard failed: ${errorMessage(error)}`);
    }
  }, [notify]);

  const applyChanges = useCallback(
    async (mode: NodeType) => {
      const node = stateRef.current.nodes[mode];
      const changes = effectiveChanges(node);
      const entries = Object.entries(changes);
      if (!entries.length) return;

      const payload = entries.map(([lookupKey, value]) => ({
        ...splitChangeKey(lookupKey),
        value,
      }));

      try {
        const preflight = await api.preflight(mode, payload);
        if (preflight.findings.length) {
          const proceed = await reviewPreflight(preflight);
          if (!proceed) {
            notify('info', 'Apply canceled after preflight review.');
            return;
          }
        }

        // Clear server-side pending entries that are no longer part of the
        // reviewed change set before staging the exact batch.
        for (const lookupKey of Object.keys(node.pending)) {
          if (hasOwn(changes, lookupKey)) continue;
          const { section, key } = splitChangeKey(lookupKey);
          await api.discardChange(mode, section, key);
        }
        for (const change of payload) {
          await api.stageChange(mode, change);
        }

        const result = await api.apply(mode);
        dispatch({ type: 'mode/reset', mode });
        notify(
          'success',
          `Applied ${result.changes} change${result.changes === 1 ? '' : 's'} to ${
            result.configMap
          }. Restart pods to take effect.`,
        );
        await refresh({ silent: true });
      } catch (error) {
        notify('error', `Apply failed: ${errorMessage(error)}`);
      }
    },
    [notify, refresh, reviewPreflight],
  );

  const restart = useCallback(
    async (mode: NodeType) => {
      try {
        const result = await api.restart(mode);
        notify('success', result.note || `Restart requested for ${mode} nodes.`);
      } catch (error) {
        notify('error', `Restart failed: ${errorMessage(error)}`);
      }
    },
    [notify],
  );

  const changesFor = useCallback(
    (mode: NodeType) => effectiveChanges(stateRef.current.nodes[mode]),
    [],
  );

  const exportPayload = useCallback(() => {
    const meta = effectiveChanges(stateRef.current.nodes.meta);
    const data = effectiveChanges(stateRef.current.nodes.data);
    return {
      generatedAt: new Date().toISOString(),
      changes: { meta, data },
      counts: {
        meta: Object.keys(meta).length,
        data: Object.keys(data).length,
      },
    };
  }, []);

  return useMemo(
    () => ({
      state,
      refresh,
      stageValue,
      discardOne,
      discardAll,
      applyChanges,
      restart,
      exportPayload,
      changesFor,
    }),
    [
      state,
      refresh,
      stageValue,
      discardOne,
      discardAll,
      applyChanges,
      restart,
      exportPayload,
      changesFor,
    ],
  );
}