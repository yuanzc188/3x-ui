import { useEffect, useMemo, useRef, useState } from 'react';
import type { ClipboardEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { Form, Input, InputNumber, Modal, Select, Switch, message } from 'antd';
import dayjs from 'dayjs';

import { useInboundOptions } from '@/api/queries/useInboundOptions';
import type { NodeRecord } from '@/api/queries/useNodesQuery';
import { DateTimePicker, selectTagRender } from '@/components/form';
import { RandomUtil } from '@/utils';
import {
  forwardInboundLabel,
  inboundAlreadyBound,
  parsePastedPort,
  parsePastedProxy,
} from '../helpers';
import type { ForwardDraft, ForwardGroup, ForwardRule } from '../types';

interface Props {
  open: boolean;
  editing: ForwardRule | ForwardGroup | null;
  rules: ForwardRule[];
  nodes?: NodeRecord[];
  onCancel: () => void;
  onSave: (rule: ForwardDraft) => Promise<unknown>;
}

const emptyValues: Partial<ForwardRule> = {
  destType: 'socks',
  enable: true,
  destPort: 1080,
  domainLimit: false,
  expiryTime: 0,
};

// Bound as the Form.Item child, not via Form.useWatch: the watch lands a macrotask
// late, and the picker then closes on the stale null and clears the pick.
function ExpiryPicker({
  id,
  value,
  onChange,
}: {
  id?: string;
  value?: number;
  onChange?: (ms: number) => void;
}) {
  const { t } = useTranslation();
  return (
    <DateTimePicker
      id={id}
      aria-label={t('pages.portForward.expiry')}
      value={value && value > 0 ? dayjs(value) : null}
      onChange={(d) => onChange?.(d ? d.valueOf() : 0)}
      showTime={false}
      format="YYYY-MM-DD"
    />
  );
}

export default function ForwardFormModal({
  open,
  editing,
  rules,
  nodes = [],
  onCancel,
  onSave,
}: Props) {
  const { t } = useTranslation();
  const [messageApi, messageContextHolder] = message.useMessage();
  const [form] = Form.useForm<ForwardDraft>();
  const [saving, setSaving] = useState(false);
  const groupKey = useRef('');
  const legacySeeded = useRef(false);
  const { data: inbounds = [] } = useInboundOptions();
  const domainLimit = Form.useWatch('domainLimit', form);

  useEffect(() => {
    if (!open) return;
    // The store outlives the hidden modal; without the reset, Add inherits the last edit.
    form.resetFields();
    groupKey.current = editing?.groupKey || RandomUtil.randomUUID();
    legacySeeded.current = false;
    const bindings = editing && 'bindings' in editing ? editing.bindings : editing ? [editing] : [];
    form.setFieldsValue({
      ...emptyValues,
      ...editing,
      inboundIds: bindings.flatMap((r) => (r.inboundId ? [r.inboundId] : [])),
    });
  }, [open, editing, form]);

  useEffect(() => {
    if (!open || !editing || editing.groupKey || legacySeeded.current) return;
    const id = inbounds.find((ib) => ib.tag === editing.inboundTag)?.id;
    if (id != null) {
      legacySeeded.current = true;
      if (!form.getFieldValue('inboundIds')?.length) form.setFieldValue('inboundIds', [id]);
    }
  }, [open, editing, inbounds, form]);

  // A pasted port replaces the field; the native paste splices it into the old digits.
  const pastePort = (e: ClipboardEvent<HTMLInputElement>) => {
    const port = parsePastedPort(e.clipboardData.getData('text'));
    if (port === null) return;
    e.preventDefault();
    form.setFields([{ name: 'destPort', value: port, errors: [] }]);
  };

  const pasteProxy = (e: ClipboardEvent<HTMLInputElement>) => {
    const proxy = parsePastedProxy(e.clipboardData.getData('text'));
    if (!proxy) return;
    e.preventDefault();
    form.setFieldsValue(proxy);
  };

  const inboundOptions = useMemo(() => {
    const names = new Map(nodes.map((node) => [node.id, node.name]));
    return inbounds
      .filter((ib) => !!ib.tag)
      .map((ib) => ({
        value: ib.id,
        label: forwardInboundLabel(
          ib,
          ib.nodeId == null
            ? t('pages.inbounds.localPanel')
            : names.get(ib.nodeId) || `#${ib.nodeId}`,
        ),
        disabled: inboundAlreadyBound(rules, ib, editing),
      }));
  }, [inbounds, nodes, rules, editing, t]);

  const handleOk = async () => {
    const values = await form.validateFields();
    if (
      inbounds.some(
        (ib) => values.inboundIds?.includes(ib.id) && inboundAlreadyBound(rules, ib, editing),
      )
    ) {
      messageApi.error(t('pages.portForward.duplicateInbound'));
      return;
    }
    setSaving(true);
    try {
      const res = (await onSave({
        ...values,
        id: editing?.id,
        inboundId: editing?.inboundId,
        enable: editing?.enable ?? true,
        groupKey: groupKey.current,
      })) as { success?: boolean } | undefined;
      if (res?.success) onCancel();
    } finally {
      setSaving(false);
    }
  };

  return (
    <>
      {messageContextHolder}
      <Modal
        open={open}
        title={editing ? t('edit') : t('pages.portForward.addRule')}
        onOk={handleOk}
        onCancel={onCancel}
        confirmLoading={saving}
        destroyOnHidden
      >
        <Form form={form} layout="vertical" initialValues={emptyValues}>
          <Form.Item
            name="inboundIds"
            label={t('pages.portForward.inbound')}
            rules={[{ type: 'array', required: true, min: 1, max: 128 }]}
          >
            <Select
              mode="multiple"
              options={inboundOptions}
              showSearch
              optionFilterProp="label"
              tagRender={selectTagRender}
            />
          </Form.Item>
          <Form.Item
            name="destType"
            label={t('pages.portForward.destType')}
            rules={[{ required: true }]}
          >
            <Select
              options={[
                { value: 'socks', label: 'SOCKS5' },
                { value: 'http', label: 'HTTP' },
              ]}
            />
          </Form.Item>
          <Form.Item
            name="destAddress"
            label={t('pages.portForward.destAddress')}
            extra={t('pages.portForward.pasteProxyHint')}
            rules={[{ required: true }]}
          >
            <Input placeholder="1.2.3.4" onPaste={pasteProxy} />
          </Form.Item>
          <Form.Item
            name="destPort"
            label={t('pages.portForward.destPort')}
            rules={[{ required: true }]}
          >
            <InputNumber min={1} max={65535} style={{ width: '100%' }} onPaste={pastePort} />
          </Form.Item>
          <Form.Item name="username" label={t('pages.portForward.username')}>
            <Input autoComplete="off" />
          </Form.Item>
          <Form.Item name="password" label={t('pages.portForward.password')}>
            <Input.Password autoComplete="new-password" />
          </Form.Item>
          <Form.Item
            name="remark"
            label={t('pages.portForward.remark')}
            extra={t('pages.portForward.remarkHint')}
          >
            <Input />
          </Form.Item>

          <Form.Item
            name="domainLimit"
            label={t('pages.portForward.domainLimit')}
            valuePropName="checked"
          >
            <Switch />
          </Form.Item>
          {domainLimit && (
            <Form.Item
              name="domains"
              label={t('pages.portForward.domains')}
              extra={t('pages.portForward.domainsHint')}
            >
              <Input.TextArea rows={5} placeholder={'domain:tiktok.com\ngeosite:tiktok'} />
            </Form.Item>
          )}

          <Form.Item
            name="expiryTime"
            label={t('pages.portForward.expiry')}
            extra={t('pages.portForward.expiryHint')}
          >
            <ExpiryPicker />
          </Form.Item>
        </Form>
      </Modal>
    </>
  );
}
