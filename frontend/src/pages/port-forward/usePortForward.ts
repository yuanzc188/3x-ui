import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { HttpUtil } from '@/utils';
import { keys } from '@/api/queryKeys';
import type {
  ForwardDelivery,
  ForwardDraft,
  ForwardGroup,
  ForwardRule,
  ForwardSettings,
} from './types';

async function fetchRules(): Promise<ForwardRule[]> {
  const msg = await HttpUtil.get<ForwardRule[]>('/panel/api/forward/list', undefined, {
    silent: true,
  });
  if (!msg?.success) throw new Error(msg?.msg || 'Failed to fetch forward rules');
  return Array.isArray(msg.obj) ? (msg.obj as ForwardRule[]) : [];
}

async function fetchSettings(): Promise<ForwardSettings> {
  const msg = await HttpUtil.get<ForwardSettings>('/panel/api/forward/settings', undefined, {
    silent: true,
  });
  if (!msg?.success) throw new Error(msg?.msg || 'Failed to fetch forward settings');
  return msg.obj ?? { globalDomains: '', checkUrl: '' };
}

export function usePortForward() {
  const qc = useQueryClient();
  const invalidate = () => qc.invalidateQueries({ queryKey: keys.portForward.root() });

  const query = useQuery({ queryKey: keys.portForward.list(), queryFn: fetchRules });
  const settingsQuery = useQuery({ queryKey: keys.portForward.settings(), queryFn: fetchSettings });
  const pendingQuery = useQuery({
    queryKey: keys.portForward.pending(),
    queryFn: async () => {
      const msg = await HttpUtil.get<ForwardDelivery[]>('/panel/api/forward/pending', undefined, {
        silent: true,
      });
      if (!msg?.success) throw new Error(msg?.msg || 'Failed to fetch pending forward rules');
      return msg.obj ?? [];
    },
    refetchInterval: (q) => (q.state.data?.length ? 10_000 : false),
  });

  const saveMut = useMutation({
    mutationFn: (draft: ForwardDraft) => {
      const { groupKey, inboundIds, ...rule } = draft;
      return HttpUtil.post(`/panel/api/forward/groups/${groupKey}`, {
        rule,
        targets: inboundIds?.map((id) => ({ id })),
        legacyId: draft.inboundId == null ? draft.id : undefined,
      });
    },
    onSuccess: (msg) => {
      if (msg?.success) invalidate();
    },
  });
  const removeMut = useMutation({
    mutationFn: (rule: ForwardGroup) =>
      HttpUtil.post(
        rule.groupKey
          ? `/panel/api/forward/groups/${rule.groupKey}/delete`
          : `/panel/api/forward/del/${rule.id}`,
      ),
    onSuccess: (msg) => {
      if (msg?.success) invalidate();
    },
  });
  const enableMut = useMutation({
    mutationFn: ({ rule, enable }: { rule: ForwardGroup; enable: boolean }) =>
      HttpUtil.post(
        rule.groupKey
          ? `/panel/api/forward/groups/${rule.groupKey}/enable`
          : `/panel/api/forward/setEnable/${rule.id}`,
        { enable },
      ),
    onSuccess: (msg) => {
      if (msg?.success) invalidate();
    },
  });
  const checkMut = useMutation({
    mutationFn: (rule: ForwardGroup) =>
      Promise.all(
        rule.bindings.map(({ id }) => HttpUtil.post<ForwardRule>(`/panel/api/forward/check/${id}`)),
      ),
    onSettled: () => invalidate(),
  });
  const settingsMut = useMutation({
    mutationFn: (s: ForwardSettings) => HttpUtil.post('/panel/api/forward/settings', s),
    onSuccess: (msg) => {
      if (msg?.success) invalidate();
    },
  });

  return {
    rules: query.data ?? [],
    pending: pendingQuery.data ?? [],
    loading: query.isFetching,
    error: (query.error as Error | null) ?? null,
    settings: settingsQuery.data ?? null,
    refresh: invalidate,
    save: (rule: ForwardDraft) => saveMut.mutateAsync(rule),
    remove: (rule: ForwardGroup) => removeMut.mutateAsync(rule),
    setEnable: (rule: ForwardGroup, enable: boolean) => enableMut.mutateAsync({ rule, enable }),
    checkNow: (rule: ForwardGroup) => checkMut.mutateAsync(rule),
    saveSettings: (s: ForwardSettings) => settingsMut.mutateAsync(s),
  };
}
