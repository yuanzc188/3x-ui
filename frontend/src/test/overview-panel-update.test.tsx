import { fireEvent, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { waitForPanelUpdate } from '@/api/panelUpdate';
import { Status } from '@/models/status';
import IndexPage from '@/pages/index/IndexPage';
import { HttpUtil, Msg } from '@/utils';
import { renderWithProviders } from './test-utils';

vi.mock('@/layouts/AppSidebar', () => ({ default: () => null }));
vi.mock('@/components/viz', () => ({ Sparkline: () => null }));
vi.mock('@/api/queries/useStatusQuery', () => ({
  useStatusQuery: () => ({
    status: statusFixture,
    fetched: true,
    fetchError: '',
    refresh: () => {},
  }),
}));
vi.mock('@/api/panelUpdate', () => ({ waitForPanelUpdate: vi.fn() }));

const statusFixture = new Status();
const releaseTag = 'v3.11.0-fw4';
const runId = '1735689600123456789';

afterEach(() => {
  vi.restoreAllMocks();
  vi.mocked(waitForPanelUpdate).mockReset();
});

describe('dashboard panel update', () => {
  it('hides the update action when the installed release is current', async () => {
    vi.spyOn(HttpUtil, 'get').mockResolvedValue(
      new Msg(true, '', {
        currentVersion: releaseTag,
        latestVersion: releaseTag,
        updateAvailable: false,
      }),
    );
    renderWithProviders(<IndexPage />);

    await screen.findByText(releaseTag);
    expect(screen.queryByRole('button', { name: /Update to/ })).toBeNull();
  });

  it('starts the fork update immediately and waits for its run', async () => {
    vi.spyOn(HttpUtil, 'get').mockResolvedValue(
      new Msg(true, '', {
        currentVersion: 'v3.11.0-fw3',
        latestVersion: releaseTag,
        updateAvailable: true,
      }),
    );
    const post = vi.spyOn(HttpUtil, 'post').mockImplementation(async (url) => {
      return new Msg(true, '', url.endsWith('/updateForkPanel') ? { tag: releaseTag, runId } : {});
    });
    vi.mocked(waitForPanelUpdate).mockResolvedValue('failed');
    renderWithProviders(<IndexPage />);

    fireEvent.click(await screen.findByRole('button', { name: `Update to ${releaseTag}` }));

    await waitFor(() => {
      expect(waitForPanelUpdate).toHaveBeenCalledWith(
        '/panel/api/server/getUpdateStatus',
        runId,
        expect.any(AbortSignal),
      );
    });
    expect(post).toHaveBeenCalledWith(
      '/panel/api/server/updateForkPanel',
      undefined,
      expect.anything(),
    );
    expect(screen.queryByRole('dialog')).toBeNull();
  });
});
