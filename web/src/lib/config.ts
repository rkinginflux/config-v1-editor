import type { ConfigSection, NodeType, SchemaSetting } from '../types';

export type ChangeMap = Record<string, string>;
export type SchemaIndex = Record<string, SchemaSetting>;

export interface DisplaySetting {
  section: string;
  key: string;
  value: string;
  inherited: boolean;
}

export interface DisplaySection {
  name: string;
  settings: DisplaySetting[];
}

export interface NodeConfigData {
  sections: ConfigSection[];
  baseline: ChangeMap;
  schema: SchemaIndex;
  pending: ChangeMap;
  drafts: ChangeMap;
}

const hasOwn = (obj: object, key: string) =>
  Object.prototype.hasOwnProperty.call(obj, key);

export function changeKey(section: string, key: string): string {
  return `${section}.${key}`;
}

export function splitChangeKey(lookupKey: string): { section: string; key: string } {
  const index = lookupKey.indexOf('.');
  if (index < 0) return { section: '', key: lookupKey };
  return {
    section: lookupKey.slice(0, index),
    key: lookupKey.slice(index + 1),
  };
}

export function indexSchema(settings: SchemaSetting[]): SchemaIndex {
  const index: SchemaIndex = {};
  for (const setting of settings) {
    index[changeKey(setting.section, setting.key)] = setting;
  }
  return index;
}

/**
 * Parses the raw INI document the same way the Go API does. The API returns
 * pending values already merged into its `sections` response, so the UI parses
 * `raw` when it needs the true on-disk baseline.
 */
export function parseRawConfig(raw: string): ConfigSection[] {
  const sections: ConfigSection[] = [];
  const sectionIndex = new Map<string, number>();
  let currentSection = '';

  for (const line of raw.split('\n')) {
    const trimmed = line.trim();
    if (!trimmed || trimmed.startsWith('#')) continue;

    if (trimmed.startsWith('[') && trimmed.endsWith(']')) {
      currentSection = trimmed.slice(1, -1);
      if (!sectionIndex.has(currentSection)) {
        sectionIndex.set(currentSection, sections.length);
        sections.push({ name: currentSection, settings: [] });
      }
      continue;
    }

    const eq = line.indexOf('=');
    if (eq < 0) continue;

    if (!currentSection) {
      currentSection = 'global';
      if (!sectionIndex.has('global')) {
        sections.unshift({ name: 'global', settings: [] });
        sectionIndex.clear();
        sections.forEach((section, index) => sectionIndex.set(section.name, index));
      }
    }

    const key = line.slice(0, eq).trim();
    const value = line
      .slice(eq + 1)
      .trim()
      .replace(/^"+/, '')
      .replace(/"+$/, '');
    const index = sectionIndex.get(currentSection);
    if (index === undefined) continue;
    sections[index].settings.push({ section: currentSection, key, value });
  }

  return sections;
}

export function baselineFromSections(sections: ConfigSection[]): ChangeMap {
  const baseline: ChangeMap = {};
  for (const section of sections) {
    for (const setting of section.settings) {
      baseline[changeKey(section.name, setting.key)] = setting.value;
    }
  }
  return baseline;
}

export function referenceValue(node: NodeConfigData, lookupKey: string): string | undefined {
  if (hasOwn(node.baseline, lookupKey)) return node.baseline[lookupKey];
  return node.schema[lookupKey]?.default;
}

/**
 * Local drafts override server-side pending changes. Entries that match the
 * on-disk value (or schema default for an inherited key) are not changes.
 * Server pending entries stay visible so they can always be reviewed and
 * discarded, even if the underlying ConfigMap changed underneath them.
 */
export function effectiveChanges(node: NodeConfigData): ChangeMap {
  const changes: ChangeMap = { ...node.pending };
  for (const [lookupKey, value] of Object.entries(node.drafts)) {
    const reference = referenceValue(node, lookupKey);
    if (reference !== undefined && reference === value) {
      delete changes[lookupKey];
    } else {
      changes[lookupKey] = value;
    }
  }
  return changes;
}

export function valueFor(node: NodeConfigData, section: string, key: string): string {
  const lookupKey = changeKey(section, key);
  if (hasOwn(node.drafts, lookupKey)) return node.drafts[lookupKey];
  if (hasOwn(node.pending, lookupKey)) return node.pending[lookupKey];
  if (hasOwn(node.baseline, lookupKey)) return node.baseline[lookupKey];
  return node.schema[lookupKey]?.default ?? '';
}

export function isChanged(node: NodeConfigData, section: string, key: string): boolean {
  return hasOwn(effectiveChanges(node), changeKey(section, key));
}

/**
 * Builds renderable sections from the on-disk config plus schema defaults.
 * Only sections present in the live config are shown; schema entries are
 * scoped to the current node type by the caller.
 */
export function buildDisplaySections(
  node: NodeConfigData,
): DisplaySection[] {
  const sections: DisplaySection[] = node.sections.map((section) => ({
    name: section.name,
    settings: section.settings.map((setting) => ({
      section: section.name,
      key: setting.key,
      value: setting.value,
      inherited: false,
    })),
  }));

  const byName = new Map(sections.map((section) => [section.name, section]));
  const seen = new Set<string>();
  for (const section of sections) {
    for (const setting of section.settings) {
      seen.add(changeKey(section.name, setting.key));
    }
  }

  for (const doc of Object.values(node.schema)) {
    const section = byName.get(doc.section);
    if (!section) continue;
    const lookupKey = changeKey(doc.section, doc.key);
    if (seen.has(lookupKey)) continue;
    section.settings.push({
      section: doc.section,
      key: doc.key,
      value: doc.default,
      inherited: true,
    });
    seen.add(lookupKey);
  }

  return sections;
}

const basicKeys = new Set([
  'auth-enabled',
  'https-enabled',
  'https-certificate',
  'https-private-key',
  'license-key',
  'license-path',
  'meta-tls-enabled',
  'meta-auth-enabled',
  'meta-internal-shared-secret',
  'shared-secret',
  'internal-shared-secret',
  'password-hash',
  'ensure-fips',
  'dir',
  'wal-dir',
  'index-version',
  'query-timeout',
  'max-concurrent-queries',
]);

const basicSections = new Set([
  'global',
  'enterprise',
  'http',
  'cluster',
  'meta',
  'data',
  'logging',
]);

export function isBasicSetting(
  section: string,
  key: string,
  doc?: SchemaSetting,
): boolean {
  if (doc?.highImpact) return true;
  return basicSections.has(section) && basicKeys.has(key);
}

export interface FilterOptions {
  search: string;
  view: 'basic' | 'advanced';
  highImpactOnly: boolean;
}

export function filterSections(
  node: NodeConfigData,
  options: FilterOptions,
): DisplaySection[] {
  const term = options.search.trim().toLowerCase();
  const result: DisplaySection[] = [];

  for (const section of buildDisplaySections(node)) {
    const settings = section.settings.filter((setting) => {
      const doc = node.schema[changeKey(section.name, setting.key)];
      if (options.view === 'basic' && !isBasicSetting(section.name, setting.key, doc)) {
        return false;
      }
      if (options.highImpactOnly && !doc?.highImpact) return false;
      if (!term) return true;
      const currentValue = valueFor(node, section.name, setting.key);
      return (
        setting.key.toLowerCase().includes(term) ||
        currentValue.toLowerCase().includes(term) ||
        section.name.toLowerCase().includes(term) ||
        (doc?.description ?? '').toLowerCase().includes(term) ||
        (doc?.env ?? '').toLowerCase().includes(term)
      );
    });
    if (settings.length) result.push({ name: section.name, settings });
  }

  return result;
}

export function countSettings(sections: DisplaySection[]): number {
  return sections.reduce((total, section) => total + section.settings.length, 0);
}

export function pendingFromResponse(
  changes: { type: string; section: string; key: string; value: string }[],
  type: NodeType,
): ChangeMap {
  const pending: ChangeMap = {};
  for (const change of changes) {
    if (change.type !== type) continue;
    pending[changeKey(change.section, change.key)] = change.value;
  }
  return pending;
}