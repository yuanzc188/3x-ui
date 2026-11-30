import { memo } from 'react';
import { useTranslation } from 'react-i18next';
import { Button, Dropdown, Popover, Space, Tag, Tooltip } from 'antd';
import {
  CalendarOutlined,
  DeleteOutlined,
  EditOutlined,
  FileTextOutlined,
  InfoCircleOutlined,
  QrcodeOutlined,
  RetweetOutlined,
} from '@ant-design/icons';

import { formatInboundLabel } from '@/lib/inbounds/label';
import type { InboundOption } from '@/hooks/useClients';
import type { NodeRecord } from '@/api/queries/useNodesQuery';
import { RENEW_MONTH_OPTIONS } from './renew';

const ICON_BUTTON_STYLE = { fontSize: 16 } as const;

interface ClientRowActionsProps {
  email: string;
  onShowQr: (email: string) => void;
  onShowInfo: (email: string) => void;
  onShowUsage: (email: string) => void;
  onResetTraffic: (email: string) => void;
  onRenew: (email: string, months: number) => void;
  onEdit: (email: string) => void;
  onDelete: (email: string) => void;
}

// Five Tooltip-wrapped buttons per row, none of which depend on traffic. Left
// inline they re-ran rc-tooltip's alignment machinery for every visible row on
// every traffic push — 125 Tooltips on a 25-row page, five seconds apart.
// Keyed on the email rather than the row object, because a push replaces the row
// object of every client whose counters moved; the page resolves the live row.
export const ClientRowActions = memo(function ClientRowActions({
  email,
  onShowQr,
  onShowInfo,
  onShowUsage,
  onResetTraffic,
  onRenew,
  onEdit,
  onDelete,
}: ClientRowActionsProps) {
  const { t } = useTranslation();
  return (
    <Space size={4}>
      <Tooltip title={t('pages.clients.qrCode')}>
        <Button
          size="small"
          type="text"
          style={ICON_BUTTON_STYLE}
          icon={<QrcodeOutlined aria-hidden />}
          aria-label={t('pages.clients.qrCode')}
          onClick={() => onShowQr(email)}
        />
      </Tooltip>
      <Tooltip title={t('pages.clients.clientInfo')}>
        <Button
          size="small"
          type="text"
          style={ICON_BUTTON_STYLE}
          icon={<InfoCircleOutlined aria-hidden />}
          aria-label={t('pages.clients.clientInfo')}
          onClick={() => onShowInfo(email)}
        />
      </Tooltip>
      <Tooltip title={t('pages.clients.usageLog')}>
        <Button
          size="small"
          type="text"
          style={ICON_BUTTON_STYLE}
          icon={<FileTextOutlined aria-hidden />}
          aria-label={t('pages.clients.usageLog')}
          onClick={() => onShowUsage(email)}
        />
      </Tooltip>
      <Tooltip title={t('pages.inbounds.resetTraffic')}>
        <Button
          size="small"
          type="text"
          style={ICON_BUTTON_STYLE}
          icon={<RetweetOutlined aria-hidden />}
          aria-label={t('pages.inbounds.resetTraffic')}
          onClick={() => onResetTraffic(email)}
        />
      </Tooltip>
      <Dropdown
        trigger={['click']}
        menu={{
          items: RENEW_MONTH_OPTIONS.map((n) => ({
            key: String(n),
            label: t('pages.clients.renewMonths', { n }),
            onClick: () => onRenew(email, n),
          })),
        }}
      >
        <Tooltip title={t('pages.clients.renewExtend')}>
          <Button
            size="small"
            type="text"
            style={ICON_BUTTON_STYLE}
            icon={<CalendarOutlined aria-hidden />}
            aria-label={t('pages.clients.renewExtend')}
          />
        </Tooltip>
      </Dropdown>
      <Tooltip title={t('edit')}>
        <Button
          size="small"
          type="text"
          style={ICON_BUTTON_STYLE}
          icon={<EditOutlined aria-hidden />}
          aria-label={t('edit')}
          onClick={() => onEdit(email)}
        />
      </Tooltip>
      <Tooltip title={t('delete')}>
        <Button
          size="small"
          type="text"
          danger
          style={ICON_BUTTON_STYLE}
          icon={<DeleteOutlined aria-hidden />}
          aria-label={t('delete')}
          onClick={() => onDelete(email)}
        />
      </Tooltip>
    </Space>
  );
});

const CHIP_STYLE = { margin: 2 } as const;
const OVERFLOW_CHIP_STYLE = { margin: 2, cursor: 'pointer' } as const;
const OVERFLOW_LIST_STYLE = {
  display: 'flex',
  flexDirection: 'column' as const,
  gap: 4,
  maxWidth: 280,
  maxHeight: 280,
  overflowY: 'auto' as const,
};

interface ClientInboundChipsProps {
  ids: number[];
  inboundsById: Record<number, InboundOption>;
  protocolColors: Record<string, string>;
  chipLimit: number;
}

// Attachments never change on a traffic push either, so the same memoisation
// applies: one Tooltip per visible chip plus a Popover for the overflow.
export const ClientInboundChips = memo(function ClientInboundChips({
  ids,
  inboundsById,
  protocolColors,
  chipLimit,
}: ClientInboundChipsProps) {
  if (ids.length === 0) return <span className="cell-empty">—</span>;

  const label = (id: number) => {
    const ib = inboundsById[id];
    return formatInboundLabel(ib?.tag, ib?.remark);
  };
  const chip = (id: number) => {
    const proto = (inboundsById[id]?.protocol || '').toLowerCase();
    return (
      <Tooltip key={id} title={label(id)}>
        <Tag color={protocolColors[proto] ?? 'default'} style={CHIP_STYLE}>
          {label(id)}
        </Tag>
      </Tooltip>
    );
  };

  const visible = ids.slice(0, chipLimit);
  const overflow = ids.slice(chipLimit);
  return (
    <>
      {visible.map(chip)}
      {overflow.length > 0 && (
        <Popover
          trigger="click"
          placement="bottomRight"
          content={<div style={OVERFLOW_LIST_STYLE}>{overflow.map(chip)}</div>}
        >
          <Tag color="default" style={OVERFLOW_CHIP_STYLE}>
            +{overflow.length}
          </Tag>
        </Popover>
      )}
    </>
  );
});

export const ClientNodeChips = memo(function ClientNodeChips({
  ids,
  inboundsById,
  nodesById,
}: {
  ids: number[];
  inboundsById: Record<number, InboundOption>;
  nodesById: ReadonlyMap<number, NodeRecord>;
}) {
  const { t } = useTranslation();
  const bound = new Map<number | null, string[]>();
  for (const id of ids) {
    const inbound = inboundsById[id];
    if (!inbound) continue;
    const nodeId = inbound.nodeId ?? null;
    const labels = bound.get(nodeId) ?? [];
    labels.push(formatInboundLabel(inbound.tag, inbound.remark));
    bound.set(nodeId, labels);
  }
  if (!bound.size) return <span className="cell-empty">—</span>;

  return (
    <Space size={2} wrap>
      {[...bound].map(([id, labels]) => {
        const node = id == null ? undefined : nodesById.get(id);
        const name = id == null ? t('pages.inbounds.localPanel') : node?.name || `#${id}`;
        const color =
          id == null ? 'default' : !node ? 'orange' : node.status === 'online' ? 'blue' : 'red';
        return (
          <Tooltip
            key={id ?? 'local'}
            title={[node?.address, ...labels].filter(Boolean).join(' · ')}
          >
            <Tag color={color} style={CHIP_STYLE}>
              {name}
            </Tag>
          </Tooltip>
        );
      })}
    </Space>
  );
});
