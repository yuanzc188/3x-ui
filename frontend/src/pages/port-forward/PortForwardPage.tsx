import { useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Alert, Button, Card, ConfigProvider, Layout, Space } from 'antd';
import { PlusOutlined, SettingOutlined } from '@ant-design/icons';

import { useTheme } from '@/hooks/useTheme';
import { useNodesQuery } from '@/api/queries/useNodesQuery';
import AppSidebar from '@/layouts/AppSidebar';
import { usePortForward } from './usePortForward';
import ForwardList from './list/ForwardList';
import ForwardFormModal from './form/ForwardFormModal';
import ForwardSettingsModal from './form/ForwardSettingsModal';
import type { ForwardGroup } from './types';

export default function PortForwardPage() {
  const { t } = useTranslation();
  const { isDark, isUltra, antdThemeConfig } = useTheme();
  const { rules, pending, loading, settings, save, remove, setEnable, checkNow, saveSettings } =
    usePortForward();
  const { nodes } = useNodesQuery();
  const [modalOpen, setModalOpen] = useState(false);
  const [settingsOpen, setSettingsOpen] = useState(false);
  const [editing, setEditing] = useState<ForwardGroup | null>(null);

  const pageClass = useMemo(() => {
    const classes = ['port-forward-page'];
    if (isDark) classes.push('is-dark');
    if (isUltra) classes.push('is-ultra');
    return classes.join(' ');
  }, [isDark, isUltra]);

  const openAdd = () => {
    setEditing(null);
    setModalOpen(true);
  };
  const openEdit = (rule: ForwardGroup) => {
    setEditing(rule);
    setModalOpen(true);
  };

  return (
    <ConfigProvider theme={antdThemeConfig}>
      <Layout className={pageClass}>
        <AppSidebar />

        <Layout className="content-shell">
          <Layout.Content className="content-area">
            <Card
              title={t('pages.portForward.title')}
              extra={
                <Space>
                  <Button
                    icon={<SettingOutlined aria-hidden />}
                    onClick={() => setSettingsOpen(true)}
                  >
                    {t('pages.portForward.settings')}
                  </Button>
                  <Button type="primary" icon={<PlusOutlined aria-hidden />} onClick={openAdd}>
                    {t('pages.portForward.addRule')}
                  </Button>
                </Space>
              }
            >
              {pending.length > 0 && (
                <Alert
                  type="warning"
                  showIcon
                  title={t('pages.portForward.pendingSync')}
                  description={pending.map((item) => (
                    <div key={`${item.groupKey}-${item.nodeId}`}>
                      {nodes.find((node) => node.id === item.nodeId)?.name ?? `#${item.nodeId}`}
                      {item.error && ` · ${item.error}`}
                    </div>
                  ))}
                  style={{ marginBottom: 12 }}
                />
              )}
              <ForwardList
                rules={rules}
                nodes={nodes}
                loading={loading}
                onEdit={openEdit}
                onDelete={remove}
                onToggle={setEnable}
                onCheck={checkNow}
              />
              <ForwardFormModal
                open={modalOpen}
                editing={editing}
                rules={rules}
                nodes={nodes}
                onCancel={() => setModalOpen(false)}
                onSave={save}
              />
              <ForwardSettingsModal
                open={settingsOpen}
                settings={settings}
                onCancel={() => setSettingsOpen(false)}
                onSave={saveSettings}
              />
            </Card>
          </Layout.Content>
        </Layout>
      </Layout>
    </ConfigProvider>
  );
}
