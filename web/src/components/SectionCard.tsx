import type { ChangeMap, DisplaySection, NodeConfigData } from '../lib/config';
import { changeKey, valueFor } from '../lib/config';
import { SettingRow } from './SettingRow';

interface SectionCardProps {
  section: DisplaySection;
  node: NodeConfigData;
  changes: ChangeMap;
  onCommit: (section: string, key: string, value: string) => void;
}

const hasOwn = (obj: object, key: string) =>
  Object.prototype.hasOwnProperty.call(obj, key);

export function SectionCard({ section, node, changes, onCommit }: SectionCardProps) {
  return (
    <section className="config-section">
      <header className="section-header">
        <h3>
          <span className="bracket">[</span>
          {section.name}
          <span className="bracket">]</span>
        </h3>
        <span className="section-count">
          {section.settings.length} setting{section.settings.length === 1 ? '' : 's'}
        </span>
      </header>
      <div className="setting-list">
        {section.settings.map((setting) => {
          const lookupKey = changeKey(section.name, setting.key);
          return (
            <SettingRow
              key={lookupKey}
              setting={setting}
              doc={node.schema[lookupKey]}
              value={valueFor(node, section.name, setting.key)}
              changed={hasOwn(changes, lookupKey)}
              onCommit={onCommit}
            />
          );
        })}
      </div>
    </section>
  );
}