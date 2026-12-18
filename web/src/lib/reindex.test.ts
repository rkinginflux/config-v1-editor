import { describe, expect, it } from 'vitest';
import type { ReindexStatus } from '../types';
import {
  maintenanceCommands,
  maintenancePodYaml,
  maxLogFileSizeBytes,
  parseSizeToBytes,
  reindexConfigSnippet,
  reindexSettings,
  scaleDownCommand,
  scaleUpCommand,
} from './reindex';

const status: ReindexStatus = {
  namespace: 'v1-enterprise',
  statefulSet: 'influxdb-enterprise-v1-data',
  replicas: 2,
  readyReplicas: 2,
  image: 'influxdb:1.12.3-data',
  dataDir: '/var/lib/influxdb/data',
  walDir: '/var/lib/influxdb/wal',
  volumeMountPath: '/var/lib/influxdb',
  dataRelativePath: 'data',
  walRelativePath: 'wal',
  config: {
    dir: '/var/lib/influxdb/data',
    'wal-dir': '/var/lib/influxdb/wal',
  },
  nodes: [
    {
      ordinal: 0,
      podName: 'influxdb-enterprise-v1-data-0',
      phase: 'Running',
      ready: true,
      node: 'eruption',
      pvc: 'influxdb-enterprise-v1-data-data-influxdb-enterprise-v1-data-0',
      pvcFound: true,
    },
  ],
  checks: [],
  generatedAt: '2026-12-18T00:00:00Z',
};

describe('parseSizeToBytes', () => {
  it('parses byte counts and IEC-style suffixes', () => {
    expect(parseSizeToBytes('131072')).toBe(131072);
    expect(parseSizeToBytes('128k')).toBe(131072);
    expect(parseSizeToBytes('128KB')).toBe(131072);
    expect(parseSizeToBytes('2M')).toBe(2 * 1024 * 1024);
    expect(parseSizeToBytes('1g')).toBe(1024 ** 3);
    expect(parseSizeToBytes('not-a-size')).toBeNull();
  });
});

describe('reindexSettings', () => {
  it('marks missing and matching settings', () => {
    const settings = reindexSettings(status);
    expect(settings.find((setting) => setting.key === 'index-version')).toMatchObject({
      state: 'missing',
      desired: 'tsi1',
    });

    const configured = reindexSettings({
      ...status,
      config: { ...status.config, 'index-version': 'tsi1' },
    });
    expect(configured.find((setting) => setting.key === 'index-version')?.state).toBe('ok');
  });
});

describe('runbook generation', () => {
  it('uses actual cluster names, paths and image', () => {
    const yaml = maintenancePodYaml(status, status.nodes[0]);
    expect(yaml).toContain('namespace: v1-enterprise');
    expect(yaml).toContain('image: influxdb:1.12.3-data');
    expect(yaml).toContain(
      'claimName: influxdb-enterprise-v1-data-data-influxdb-enterprise-v1-data-0',
    );
    expect(yaml).toContain('-datadir /data/data');
    expect(yaml).toContain('-waldir /data/wal');
    expect(yaml).toContain('-max-log-file-size 131072');
    expect(yaml).toContain('runAsUser: 0');
    expect(yaml).toContain('name _series');
    expect(yaml).toContain('name index');
  });

  it('generates scale and maintenance commands', () => {
    expect(scaleDownCommand(status)).toContain('--replicas=0');
    expect(scaleUpCommand(status)).toContain('--replicas=2');
    const commands = maintenanceCommands(status, status.nodes[0]);
    expect(commands).toContain('apply -f influx-maintenance-0.yaml');
    expect(commands).toContain('logs -f influx-maintenance-0');
    expect(commands).toContain('delete pod influx-maintenance-0');
  });

  it('uses configured cache values when present', () => {
    const configured: ReindexStatus = {
      ...status,
      config: {
        ...status.config,
        'cache-max-memory-size': '2147483648',
        'max-index-log-file-size': '256k',
      },
    };
    expect(maxLogFileSizeBytes(configured)).toBe(262144);
    const snippet = reindexConfigSnippet(configured);
    expect(snippet).toContain('cache-max-memory-size = 2147483648');
    expect(snippet).toContain('max-index-log-file-size = "256k"');
    expect(maintenancePodYaml(configured, status.nodes[0])).toContain(
      '-max-cache-size 2147483648',
    );
  });
});