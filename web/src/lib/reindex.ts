import type { ReindexNode, ReindexStatus } from '../types';

export interface ReindexSetting {
  key: string;
  desired: string;
  current: string;
  state: 'ok' | 'missing' | 'review';
}

const desiredSettings: { key: string; desired: string }[] = [
  { key: 'index-version', desired: 'tsi1' },
  { key: 'cache-max-memory-size', desired: '1000000000' },
  { key: 'cache-snapshot-memory-size', desired: '26214400' },
  { key: 'max-index-log-file-size', desired: '128k' },
];

export function reindexSettings(status: ReindexStatus): ReindexSetting[] {
  return desiredSettings.map(({ key, desired }) => {
    const current = status.config[key] ?? '';
    const state: ReindexSetting['state'] =
      current === desired ? 'ok' : current === '' ? 'missing' : 'review';
    return { key, desired, current, state };
  });
}

export function parseSizeToBytes(value: string): number | null {
  const match = /^(\d+(?:\.\d+)?)\s*([kmgt]?i?b?)?$/i.exec(value.trim());
  if (!match) return null;
  const amount = Number(match[1]);
  if (!Number.isFinite(amount)) return null;
  const unit = (match[2] ?? '').toLowerCase();
  const power = unit.startsWith('k')
    ? 1
    : unit.startsWith('m')
      ? 2
      : unit.startsWith('g')
        ? 3
        : unit.startsWith('t')
          ? 4
          : 0;
  return Math.round(amount * 1024 ** power);
}

export function maxCacheSize(status: ReindexStatus): string {
  return status.config['cache-max-memory-size'] || '1000000000';
}

export function maxLogFileSizeBytes(status: ReindexStatus): number {
  const configured = status.config['max-index-log-file-size'];
  if (!configured) return 131072;
  return parseSizeToBytes(configured) ?? 131072;
}

export function reindexConfigSnippet(status: ReindexStatus): string {
  const cacheMax = maxCacheSize(status);
  const cacheSnapshot = status.config['cache-snapshot-memory-size'] || '26214400';
  const maxLog = status.config['max-index-log-file-size'] || '128k';
  return [
    '[data]',
    '  index-version = "tsi1"',
    `  cache-max-memory-size = ${cacheMax}`,
    `  cache-snapshot-memory-size = ${cacheSnapshot}`,
    `  max-index-log-file-size = "${maxLog}"`,
  ].join('\n');
}

export function scaleDownCommand(status: ReindexStatus): string {
  return `kubectl -n ${status.namespace} scale statefulset ${status.statefulSet} --replicas=0`;
}

export function scaleUpCommand(status: ReindexStatus): string {
  return `kubectl -n ${status.namespace} scale statefulset ${status.statefulSet} --replicas=${status.replicas}`;
}

export function maintenancePodYaml(status: ReindexStatus, node: ReindexNode): string {
  const dataPath = status.dataRelativePath || 'data';
  const walPath = status.walRelativePath || 'wal';
  const image = status.image || '<influxdb-image>';
  const pvc = node.pvc || '<pvc-name>';
  return `apiVersion: v1
kind: Pod
metadata:
  name: influx-maintenance-${node.ordinal}
  namespace: ${status.namespace}
spec:
  restartPolicy: Never
  automountServiceAccountToken: false
  securityContext:
    runAsUser: 0
  containers:
  - name: maintenance
    image: ${image}
    imagePullPolicy: IfNotPresent
    command: ["/bin/sh", "-c"]
    args:
    - |
      # Optional: only when converting from in-memory indexes, remove old
      # _series and index directories before rebuilding TSI. Review backups
      # before uncommenting these two lines.
      # find /data/data -type d -name _series -prune -exec rm -rf {} +
      # find /data/data -type d -name index -prune -exec rm -rf {} +
      echo y | influx_inspect buildtsi \\
        -max-cache-size ${maxCacheSize(status)} \\
        -max-log-file-size ${maxLogFileSizeBytes(status)} \\
        -datadir /data/${dataPath} \\
        -waldir /data/${walPath}
    volumeMounts:
    - name: data
      mountPath: /data
  volumes:
  - name: data
    persistentVolumeClaim:
      claimName: ${pvc}`;
}

export function maintenanceCommands(status: ReindexStatus, node: ReindexNode): string {
  return [
    `kubectl -n ${status.namespace} apply -f influx-maintenance-${node.ordinal}.yaml`,
    `kubectl -n ${status.namespace} logs -f influx-maintenance-${node.ordinal}`,
    `kubectl -n ${status.namespace} delete pod influx-maintenance-${node.ordinal}`,
  ].join('\n');
}

export function verifyInspectCommand(status: ReindexStatus, node: ReindexNode): string {
  return `kubectl -n ${status.namespace} exec ${node.podName} -- command -v influx_inspect`;
}

export function podWatchCommand(status: ReindexStatus): string {
  return `kubectl -n ${status.namespace} get pods -w`;
}