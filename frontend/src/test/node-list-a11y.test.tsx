import { fireEvent, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';

import NodeList from '@/pages/nodes/NodeList';
import type { NodeRecord } from '@/schemas/node';

import { renderWithProviders } from './test-utils';

const noop = () => {};

const failing: NodeRecord = {
  id: 1,
  name: 'edge',
  guid: 'e1',
  transitive: false,
  enable: true,
  status: 'offline',
  lastError: 'dial tcp 10.0.0.2:2053: i/o timeout',
};

function renderList(
  isMobile: boolean,
  nodes = [failing],
  onForkUpdate: (nodes: NodeRecord[]) => void = noop,
) {
  renderWithProviders(
    <NodeList
      nodes={nodes}
      isMobile={isMobile}
      onAdd={noop}
      onMtls={noop}
      onEdit={noop}
      onDelete={noop}
      onProbe={noop}
      onToggleEnable={noop}
      onForkUpdate={onForkUpdate}
    />,
  );
}

// The error lived only in a hover tooltip and the enable switch had no name, so a
// screen reader heard "exclamation-circle" and "switch" (s-ui#1293).
describe('NodeList screen-reader names', () => {
  it('announces the node error from the status column', () => {
    renderList(false);

    expect(screen.getByRole('img', { name: failing.lastError }).tagName).toBe('SPAN');
  });

  it.each([false, true])('names the enable switch (mobile=%s)', (isMobile) => {
    renderList(isMobile);

    expect(screen.getByRole('switch', { name: 'Enabled' }).getAttribute('aria-checked')).toBe(
      'true',
    );
  });
});

describe('NodeList fork update', () => {
  it('calls the update handler immediately for the clicked node', () => {
    const online = { ...failing, id: 2, status: 'online' };
    const onUpdate = vi.fn();
    renderList(false, [failing, online], onUpdate);

    const [offlineAction, onlineAction] = screen.getAllByRole('button', {
      name: 'Update the fork',
    });
    expect((offlineAction as HTMLButtonElement).disabled).toBe(true);
    fireEvent.click(onlineAction as HTMLButtonElement);

    expect(onUpdate).toHaveBeenCalledExactlyOnceWith([expect.objectContaining({ id: 2 })]);
    expect(screen.queryByRole('dialog')).toBeNull();
  });
});
