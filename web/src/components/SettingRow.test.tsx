import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { SettingRow } from './SettingRow';
import type { SchemaSetting } from '../types';

const setting = {
  section: 'http',
  key: 'bind-address',
  value: ':8086',
  inherited: false,
};

const doc: SchemaSetting = {
  scope: 'both',
  section: 'http',
  key: 'bind-address',
  type: 'string',
  default: ':8086',
  description: 'HTTP bind address',
};

describe('SettingRow', () => {
  it('commits a text edit on Enter', () => {
    const onCommit = vi.fn();
    render(
      <SettingRow
        setting={setting}
        doc={doc}
        value=":8086"
        changed={false}
        onCommit={onCommit}
      />,
    );

    fireEvent.click(screen.getByTitle('Click to edit'));
    const input = screen.getByDisplayValue(':8086');
    fireEvent.change(input, { target: { value: ':9090' } });
    fireEvent.keyDown(input, { key: 'Enter' });

    expect(onCommit).toHaveBeenCalledWith('http', 'bind-address', ':9090');
  });

  it('does not commit when the cancel button is used', () => {
    const onCommit = vi.fn();
    render(
      <SettingRow
        setting={setting}
        doc={doc}
        value=":8086"
        changed={false}
        onCommit={onCommit}
      />,
    );

    fireEvent.click(screen.getByTitle('Click to edit'));
    const input = screen.getByDisplayValue(':8086');
    fireEvent.change(input, { target: { value: ':9090' } });
    const cancel = screen.getByTitle('Cancel edit');
    fireEvent.mouseDown(cancel);
    fireEvent.click(cancel);

    expect(onCommit).not.toHaveBeenCalled();
    expect(screen.getByText(':8086')).toBeInTheDocument();
  });

  it('commits boolean changes immediately from the select', () => {
    const onCommit = vi.fn();
    render(
      <SettingRow
        setting={{ ...setting, key: 'auth-enabled' }}
        doc={{ ...doc, key: 'auth-enabled', type: 'bool', default: 'false' }}
        value="false"
        changed={false}
        onCommit={onCommit}
      />,
    );

    fireEvent.click(screen.getByTitle('Click to edit'));
    fireEvent.change(screen.getByRole('combobox'), { target: { value: 'true' } });

    expect(onCommit).toHaveBeenCalledWith('http', 'auth-enabled', 'true');
  });
});