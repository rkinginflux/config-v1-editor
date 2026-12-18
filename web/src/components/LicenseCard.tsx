import { FileText } from 'lucide-react';

interface LicenseCardProps {
  license: unknown;
  secret?: string;
  error?: string | null;
}

function flatten(value: unknown, prefix = ''): { key: string; value: string }[] {
  if (value === null || value === undefined) return [];
  if (Array.isArray(value)) {
    return value.flatMap((item, index) =>
      flatten(item, prefix ? `${prefix}[${index}]` : `[${index}]`),
    );
  }
  if (typeof value === 'object') {
    return Object.entries(value as Record<string, unknown>).flatMap(([key, child]) =>
      flatten(child, prefix ? `${prefix}.${key}` : key),
    );
  }
  return [{ key: prefix, value: String(value) }];
}

export function LicenseCard({ license, secret, error }: LicenseCardProps) {
  if (error) {
    return (
      <section className="license-card error">
        <div className="license-heading">
          <FileText size={15} />
          <h3>License information</h3>
        </div>
        <p className="license-error">Unavailable: {error}</p>
      </section>
    );
  }

  if (!license) return null;
  const fields = flatten(license);
  if (!fields.length) return null;

  return (
    <section className="license-card">
      <div className="license-heading">
        <FileText size={15} />
        <h3>License information</h3>
        {secret && <span className="license-secret">{secret}</span>}
      </div>
      <div className="license-grid">
        {fields.map((field) => (
          <div className="license-item" key={field.key}>
            <span>{field.key}</span>
            <strong title={field.value}>{field.value}</strong>
          </div>
        ))}
      </div>
    </section>
  );
}