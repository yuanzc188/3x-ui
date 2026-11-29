import { useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Badge, Button, Popconfirm, Space, Switch, Table, Tag, Tooltip } from 'antd';
import type { ColumnsType } from 'antd/es/table';
import { ReloadOutlined, WarningOutlined } from '@ant-design/icons';

import { useInboundOptions } from '@/api/queries/useInboundOptions';
import type { NodeRecord } from '@/api/queries/useNodesQuery';
import { useDatepicker } from '@/hooks/useDatepicker';
import { IntlUtil } from '@/utils';
import {
  expiryLevel,
  forwardInboundLabel,
  groupForwardRules,
  whitelistMode,
  type ExpiryLevel,
} from '../helpers';
import type { ForwardGroup, ForwardRule } from '../types';

interface Props {
  rules: ForwardRule[];
  nodes: NodeRecord[];
  loading: boolean;
  onEdit: (rule: ForwardGroup) => void;
  onDelete: (rule: ForwardGroup) => void;
  onToggle: (rule: ForwardGroup, enable: boolean) => void;
  onCheck: (rule: ForwardGroup) => Promise<unknown>;
}

const EXPIRY_COLOR: Record<ExpiryLevel, string> = {
  none: 'default',
  ok: 'green',
  soon: 'orange',
  expired: 'red',
};

export default function ForwardList({
  rules,
  nodes,
  loading,
  onEdit,
  onDelete,
  onToggle,
  onCheck,
}: Props) {
  const { t } = useTranslation();
  const { datepicker } = useDatepicker();
  const { data: inbounds = [] } = useInboundOptions();
  const byId = useMemo(() => new Map(inbounds.map((ib) => [ib.id, ib])), [inbounds]);
  const byTag = useMemo(() => new Map(inbounds.map((ib) => [ib.tag, ib])), [inbounds]);
  const names = useMemo(() => new Map(nodes.map((node) => [node.id, node.name])), [nodes]);
  const groups = useMemo(() => groupForwardRules(rules), [rules]);
  const [checkingId, setCheckingId] = useState<number | null>(null);

  const runCheck = async (rule: ForwardGroup) => {
    setCheckingId(rule.id);
    try {
      await onCheck(rule);
    } finally {
      setCheckingId(null);
    }
  };

  const nodeName = (id?: number | null) =>
    id == null ? t('pages.inbounds.localPanel') : names.get(id) || `#${id}`;

  const renderHealth = (r: ForwardRule) => {
    if (!r.checkedAt) {
      return <Badge status="default" text={t('pages.portForward.notChecked')} />;
    }
    const when = `${t('pages.portForward.checkedAt')}: ${IntlUtil.formatDate(r.checkedAt, datepicker)}`;
    if (r.checkOk) {
      const parts = [r.checkIp, r.checkGeo, `${r.checkMs}ms`].filter(Boolean).join(' · ');
      return (
        <Tooltip title={when}>
          <Badge status="success" text={parts} />
        </Tooltip>
      );
    }
    return (
      <Tooltip
        title={
          <div>
            <div>{r.checkErr}</div>
            <div>{when}</div>
          </div>
        }
      >
        <Badge status="error" text={t('pages.portForward.checkFailed')} />
      </Tooltip>
    );
  };

  const columns: ColumnsType<ForwardGroup> = [
    {
      title: t('pages.portForward.inbound'),
      render: (_: unknown, group) =>
        group.bindings.map((binding) => {
          const inbound = binding.inboundId
            ? byId.get(binding.inboundId)
            : byTag.get(binding.inboundTag);
          return (
            <div key={binding.id}>
              <Space size={4} wrap>
                <span>
                  {inbound
                    ? forwardInboundLabel(inbound, nodeName(inbound.nodeId))
                    : binding.inboundTag}
                </span>
                {!inbound && <Tag color="error">{t('pages.portForward.orphanInbound')}</Tag>}
                {binding.sniffingOff && (
                  <Tooltip title={t('pages.portForward.sniffingOffHint')}>
                    <Tag color="warning" icon={<WarningOutlined aria-hidden />}>
                      {t('pages.portForward.sniffingOff')}
                    </Tag>
                  </Tooltip>
                )}
              </Space>
            </div>
          );
        }),
    },
    {
      title: t('pages.portForward.destAddress'),
      render: (_: unknown, r: ForwardRule) =>
        `${r.destType === 'http' ? 'HTTP' : 'SOCKS5'} ${r.destAddress}:${r.destPort}`,
    },
    { title: t('pages.portForward.remark'), dataIndex: 'remark' },
    {
      title: t('pages.portForward.whitelist'),
      render: (_: unknown, r: ForwardRule) => {
        const mode = whitelistMode(r);
        const color = mode === 'off' ? 'default' : mode === 'global' ? 'blue' : 'purple';
        return <Tag color={color}>{t(`pages.portForward.whitelist_${mode}`)}</Tag>;
      },
    },
    {
      title: t('pages.portForward.health'),
      render: (_: unknown, group) => {
        const byNode = new Map(group.bindings.map((r) => [r.nodeId, r]));
        if (byNode.size === 1) return renderHealth(group);
        return [...byNode.values()].map((rule) => (
          <div key={rule.id}>
            {nodeName(rule.nodeId)} · {renderHealth(rule)}
          </div>
        ));
      },
    },
    {
      title: t('pages.portForward.expiry'),
      dataIndex: 'expiryTime',
      render: (v: number) => {
        const level = expiryLevel(v, Date.now());
        return (
          <Tag color={EXPIRY_COLOR[level]}>
            {level === 'none' ? '—' : IntlUtil.formatDate(v, datepicker)}
          </Tag>
        );
      },
    },
    {
      title: t('pages.portForward.enable'),
      dataIndex: 'enable',
      render: (enable: boolean, r: ForwardGroup) => (
        <Switch
          checked={enable}
          disabled={r.managed}
          aria-label={t('pages.portForward.enable')}
          onChange={(v) => onToggle(r, v)}
        />
      ),
    },
    {
      title: '',
      key: 'actions',
      render: (_: unknown, r: ForwardGroup) => (
        <Space>
          <Tooltip title={t('pages.portForward.checkNow')}>
            <Button
              size="small"
              icon={<ReloadOutlined aria-hidden />}
              aria-label={t('pages.portForward.checkNow')}
              loading={checkingId === r.id}
              onClick={() => runCheck(r)}
            />
          </Tooltip>
          {r.managed ? (
            <Tag>{t('pages.portForward.managedByParent')}</Tag>
          ) : (
            <>
              <Button size="small" onClick={() => onEdit(r)}>
                {t('edit')}
              </Button>
              <Popconfirm title={t('delete')} onConfirm={() => onDelete(r)}>
                <Button size="small" danger>
                  {t('delete')}
                </Button>
              </Popconfirm>
            </>
          )}
        </Space>
      ),
    },
  ];

  return (
    <Table
      rowKey={(rule) => rule.groupKey || rule.id}
      loading={loading}
      columns={columns}
      dataSource={groups}
      pagination={false}
      scroll={{ x: true }}
    />
  );
}
