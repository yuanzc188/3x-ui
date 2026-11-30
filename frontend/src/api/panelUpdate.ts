import type { PanelUpdateStatus } from '@/generated/types';
import { HttpUtil, PromiseUtil } from '@/utils';

export async function waitForPanelUpdate(
  statusPath: string,
  runId: string,
  signal: AbortSignal,
): Promise<'success' | 'failed' | 'unconfirmed'> {
  const deadline = Date.now() + 8 * 60_000;
  while (!signal.aborted && Date.now() < deadline) {
    await PromiseUtil.sleep(4_000);
    if (signal.aborted) break;
    const msg = await HttpUtil.get<PanelUpdateStatus>(statusPath, undefined, {
      signal,
      silent: true,
      timeout: 11_000,
    });
    if (!msg.success || msg.obj?.runId !== runId) continue;
    if (msg.obj.state === 'success' || msg.obj.state === 'failed') return msg.obj.state;
  }
  return 'unconfirmed';
}
