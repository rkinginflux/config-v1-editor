import { describe, expect, it } from 'vitest';
import {
  baselineFromSections,
  buildDisplaySections,
  changeKey,
  countSettings,
  effectiveChanges,
  filterSections,
  indexSchema,
  parseRawConfig,
  pendingFromResponse,
  splitChangeKey,
  valueFor,
  type NodeConfigData,
} from './config';
import type { SchemaSetting } from '../types';

const raw = `# global settings
reporting-disabled = false
license-key = "abc-123"

[meta]
  dir = "/var/lib/influxdb/meta"
  auth-enabled = true

[http]
  bind-address = ":8086"
  https-enabled = false
`;

function schema(settings: Partial<SchemaSetting>[]): SchemaSetting[] {
  return settings.map((setting) => ({
    scope: 'both',
    section: 'global',
    key: 'example',
    type: 'string',
    default: '',
    description: '',
    ...setting,
  }));
}

function node(overrides: Partial<NodeConfigData> = {}): NodeConfigData {
  const sections = parseRawConfig(raw);
  return {
    sections,
    baseline: baselineFromSections(sections),
    schema: indexSchema(
      schema([
        { section: 'global', key: 'reporting-disabled', type: 'bool', default: 'false' },
        { section: 'global', key: 'license-key', default: '', sensitive: true },
        { section: 'meta', key: 'dir', default: '/var/lib/influxdb/meta' },
        { section: 'meta', key: 'auth-enabled', type: 'bool', default: 'false' },
        { section: 'meta', key: 'meta-tls-enabled', type: 'bool', default: 'false' },
        { section: 'http', key: 'bind-address', default: ':8086' },
        { section: 'http', key: 'https-enabled', type: 'bool', default: 'false' },
        {
          section: 'http',
          key: 'max-concurrent-queries',
          type: 'int',
          default: '0',
          highImpact: true,
        },
      ]),
    ),
    pending: {},
    drafts: {},
    ...overrides,
  };
}

describe('parseRawConfig', () => {
  it('parses global settings, sections and quoted values like the Go parser', () => {
    const sections = parseRawConfig(raw);
    expect(sections.map((section) => section.name)).toEqual([
      'global',
      'meta',
      'http',
    ]);
    expect(sections[0].settings).toEqual([
      { section: 'global', key: 'reporting-disabled', value: 'false' },
      { section: 'global', key: 'license-key', value: 'abc-123' },
    ]);
    expect(sections[1].settings[0]).toEqual({
      section: 'meta',
      key: 'dir',
      value: '/var/lib/influxdb/meta',
    });
  });

  it('ignores comments and blank lines', () => {
    const sections = parseRawConfig('# comment\n\n[data]\n  # nested comment\n  wal-dir = "/tmp"\n');
    expect(sections).toHaveLength(1);
    expect(sections[0].settings[0].value).toBe('/tmp');
  });
});

describe('change keys', () => {
  it('round-trips section and key', () => {
    const key = changeKey('http', 'https-certificate');
    expect(key).toBe('http.https-certificate');
    expect(splitChangeKey(key)).toEqual({ section: 'http', key: 'https-certificate' });
  });
});

describe('effectiveChanges', () => {
  it('returns no changes when values match the on-disk baseline', () => {
    expect(effectiveChanges(node())).toEqual({});
  });

  it('merges server pending changes and local drafts, with drafts winning', () => {
    const result = effectiveChanges(
      node({
        pending: { 'http.https-enabled': 'true', 'meta.auth-enabled': 'false' },
        drafts: { 'http.https-enabled': 'false', 'meta.auth-enabled': 'true' },
      }),
    );
    // Both drafts revert the values to the on-disk baseline, so the server
    // pending entries are no longer effective changes.
    expect(result).toEqual({});
  });

  it('keeps a draft that differs from both pending and baseline', () => {
    const result = effectiveChanges(
      node({
        pending: { 'http.https-enabled': 'true' },
        drafts: { 'http.https-enabled': 'true', 'meta.auth-enabled': 'false' },
      }),
    );
    expect(result).toEqual({
      'http.https-enabled': 'true',
      'meta.auth-enabled': 'false',
    });
  });

  it('treats a draft equal to the baseline as no change', () => {
    const result = effectiveChanges(
      node({ drafts: { 'http.https-enabled': 'false' } }),
    );
    expect(result).toEqual({});
  });

  it('keeps server pending entries visible even when they match the baseline', () => {
    const result = effectiveChanges(
      node({ pending: { 'http.https-enabled': 'false' } }),
    );
    expect(result).toEqual({ 'http.https-enabled': 'false' });
  });

  it('keeps explicit empty-string edits as real changes', () => {
    const result = effectiveChanges(node({ drafts: { 'license-key': '' } }));
    expect(result).toEqual({ 'license-key': '' });
  });

  it('uses schema defaults for inherited settings', () => {
    const result = effectiveChanges(
      node({ drafts: { 'meta.meta-tls-enabled': 'false' } }),
    );
    expect(result).toEqual({});
    const changed = effectiveChanges(
      node({ drafts: { 'meta.meta-tls-enabled': 'true' } }),
    );
    expect(changed).toEqual({ 'meta.meta-tls-enabled': 'true' });
  });
});

describe('valueFor', () => {
  it('prefers drafts, then pending, then baseline', () => {
    const data = node({
      pending: { 'meta.auth-enabled': 'false' },
      drafts: { 'meta.auth-enabled': 'true' },
    });
    expect(valueFor(data, 'meta', 'auth-enabled')).toBe('true');
    expect(valueFor(data, 'meta', 'dir')).toBe('/var/lib/influxdb/meta');
    expect(valueFor(data, 'http', 'max-concurrent-queries')).toBe('0');
  });
});

describe('buildDisplaySections', () => {
  it('adds inherited defaults only to sections that exist in the live config', () => {
    const sections = buildDisplaySections(node());
    const meta = sections.find((section) => section.name === 'meta')!;
    expect(meta.settings.map((setting) => setting.key)).toContain('meta-tls-enabled');
    expect(sections.find((section) => section.name === 'cluster')).toBeUndefined();
    expect(meta.settings.find((setting) => setting.key === 'meta-tls-enabled')?.inherited).toBe(
      true,
    );
  });

  it('does not duplicate keys already present in the config', () => {
    const sections = buildDisplaySections(node());
    const http = sections.find((section) => section.name === 'http')!;
    expect(http.settings.filter((setting) => setting.key === 'https-enabled')).toHaveLength(1);
  });
});

describe('filterSections', () => {
  it('keeps basic view focused on common and high-impact settings', () => {
    const sections = filterSections(node(), {
      search: '',
      view: 'basic',
      highImpactOnly: false,
    });
    expect(countSettings(sections)).toBeGreaterThan(0);
    expect(
      sections.some((section) =>
        section.settings.some((setting) => setting.key === 'max-concurrent-queries'),
      ),
    ).toBe(true);
    expect(
      sections.some((section) =>
        section.settings.some((setting) => setting.key === 'license-key'),
      ),
    ).toBe(true);
  });

  it('filters by description, env var and high-impact flags', () => {
    const customSchema = indexSchema(
      schema([
        {
          section: 'meta',
          key: 'dir',
          default: '/var/lib/influxdb/meta',
          description: 'Storage directory for metadata',
          env: 'INFLUXDB_META_DIR',
          highImpact: true,
        },
        {
          section: 'http',
          key: 'bind-address',
          default: ':8086',
          description: 'HTTP bind address',
        },
      ]),
    );
    const data = node({ schema: customSchema });

    const byEnv = filterSections(data, {
      search: 'INFLUXDB_META_DIR',
      view: 'advanced',
      highImpactOnly: false,
    });
    expect(countSettings(byEnv)).toBe(1);
    expect(byEnv[0].settings[0].key).toBe('dir');

    const highImpact = filterSections(data, {
      search: '',
      view: 'advanced',
      highImpactOnly: true,
    });
    expect(countSettings(highImpact)).toBe(1);
    expect(highImpact[0].settings[0].key).toBe('dir');
  });

  it('matches staged values during search', () => {
    const data = node({ drafts: { 'http.bind-address': ':9999' } });
    const result = filterSections(data, {
      search: ':9999',
      view: 'advanced',
      highImpactOnly: false,
    });
    expect(countSettings(result)).toBe(1);
    expect(result[0].settings[0].key).toBe('bind-address');
  });
});

describe('pendingFromResponse', () => {
  it('selects only the requested node type', () => {
    const changes = [
      { type: 'meta', section: 'meta', key: 'dir', value: '/a' },
      { type: 'data', section: 'data', key: 'dir', value: '/b' },
    ];
    expect(pendingFromResponse(changes, 'meta')).toEqual({ 'meta.dir': '/a' });
    expect(pendingFromResponse(changes, 'data')).toEqual({ 'data.dir': '/b' });
  });
});