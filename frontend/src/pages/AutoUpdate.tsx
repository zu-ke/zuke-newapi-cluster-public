import React, { useState, useEffect, useCallback } from 'react';
import {
  Card,
  Form,
  Input,
  Button,
  Switch,
  Select,
  Table,
  Space,
  Modal,
  Progress,
  Tag,
  message,
  Divider,
  Typography,
  Row,
  Col,
  Statistic,
  Timeline,
  Tooltip,
  Badge,
} from 'antd';
import {
  SyncOutlined,
  ClockCircleOutlined,
  CheckCircleOutlined,
  CloseCircleOutlined,
  PlayCircleOutlined,
  HistoryOutlined,
  SettingOutlined,
  InfoCircleOutlined,
  ThunderboltOutlined,
} from '@ant-design/icons';
import type { ColumnsType } from 'antd/es/table';
import axios from 'axios';

const { Title, Text, Paragraph } = Typography;
const { Option } = Select;

// 高性能默认配置
const HIGH_PERFORMANCE_CONFIG: UpdateStrategy = {
  enabled: true,
  mode: 'scheduled',
  cronExpression: '0 2 * * *',
  updateSource: 'docker.io/calciumion/new-api-horizon',
  checkInterval: 86400,
  autoRestart: true,
  backupBeforeUpdate: true,
  rollbackOnFailure: true,
  notifyOnSuccess: true,
  notifyOnFailure: true,
  maxConcurrent: 100,
  timeout: 300000,
  retryAttempts: 5,
  retryDelay: 1000,
  batchSize: 50,
  healthCheckInterval: 5000,
  connectionPoolSize: 500,
  keepAliveTimeout: 120000,
  requestTimeout: 60000,
  maxSockets: 1000,
  maxFreeSockets: 256,
  enableHttp2: true,
  enableCompression: true,
  cacheMaxAge: 3600,
  prefetchEnabled: true,
  parallelDownloads: 20,
  memoryLimit: '8GB',
  cpuThreshold: 90,
};

interface UpdateStrategy {
  enabled: boolean;
  mode: 'auto' | 'manual' | 'scheduled';
  cronExpression: string;
  updateSource: string;
  checkInterval: number;
  autoRestart: boolean;
  backupBeforeUpdate: boolean;
  rollbackOnFailure: boolean;
  notifyOnSuccess: boolean;
  notifyOnFailure: boolean;
  maxConcurrent: number;
  timeout: number;
  retryAttempts: number;
  retryDelay: number;
  batchSize: number;
  healthCheckInterval: number;
  connectionPoolSize: number;
  keepAliveTimeout: number;
  requestTimeout: number;
  maxSockets: number;
  maxFreeSockets: number;
  enableHttp2: boolean;
  enableCompression: boolean;
  cacheMaxAge: number;
  prefetchEnabled: boolean;
  parallelDownloads: number;
  memoryLimit: string;
  cpuThreshold: number;
}

interface UpdateHistory {
  id: string;
  version: string;
  startTime: string;
  endTime?: string;
  status: 'pending' | 'running' | 'success' | 'failed' | 'rollback';
  progress: number;
  details: string;
  triggeredBy: string;
  duration?: number;
  affectedServices: number;
  errorMessage?: string;
}

interface UpdateProgress {
  currentStep: string;
  progress: number;
  totalSteps: number;
  currentStepProgress: number;
  status: 'idle' | 'checking' | 'downloading' | 'installing' | 'verifying' | 'restarting' | 'completed' | 'failed';
  message: string;
  details: string[];
}

const AutoUpdate: React.FC = () => {
  const [form] = Form.useForm();
  const [loading, setLoading] = useState(false);
  const [updating, setUpdating] = useState(false);
  const [strategy, setStrategy] = useState<UpdateStrategy>({ ...HIGH_PERFORMANCE_CONFIG });
  const [history, setHistory] = useState<UpdateHistory[]>([]);
  const [progress, setProgress] = useState<UpdateProgress>({
    currentStep: '',
    progress: 0,
    totalSteps: 0,
    currentStepProgress: 0,
    status: 'idle',
    message: '',
    details: [],
  });
  const [progressModalVisible, setProgressModalVisible] = useState(false);
  const [currentVersion, setCurrentVersion] = useState('1.0.0');
  const [latestVersion, setLatestVersion] = useState('1.0.0');
  const [updateAvailable, setUpdateAvailable] = useState(false);
  const [statistics, setStatistics] = useState({
    totalUpdates: 0,
    successRate: 100,
    avgDuration: 0,
    lastUpdateTime: '',
  });

  // 加载策略配置
  const loadStrategy = useCallback(async () => {
    try {
      setLoading(true);
      const response = await axios.get('/api/auto-update/strategy');
      const loadedStrategy = { ...HIGH_PERFORMANCE_CONFIG, ...response.data };
      setStrategy(loadedStrategy);
      form.setFieldsValue(loadedStrategy);
    } catch (error) {
      message.error('加载更新策略失败');
      console.error(error);
    } finally {
      setLoading(false);
    }
  }, [form]);

  // 加载更新历史
  const loadHistory = useCallback(async () => {
    try {
      const response = await axios.get('/api/auto-update/history');
      setHistory(response.data);

      // 计算统计数据
      if (response.data.length > 0) {
        const total = response.data.length;
        const successful = response.data.filter((h: UpdateHistory) => h.status === 'success').length;
        const durations = response.data
          .filter((h: UpdateHistory) => h.duration)
          .map((h: UpdateHistory) => h.duration || 0);
        const avgDuration = durations.length > 0
          ? durations.reduce((a: number, b: number) => a + b, 0) / durations.length
          : 0;
        const lastUpdate = response.data[0];

        setStatistics({
          totalUpdates: total,
          successRate: (successful / total) * 100,
          avgDuration: avgDuration / 1000, // 转换为秒
          lastUpdateTime: lastUpdate.startTime,
        });
      }
    } catch (error) {
      message.error('加载更新历史失败');
      console.error(error);
    }
  }, []);

  // 检查更新
  const checkUpdate = useCallback(async () => {
    try {
      const response = await axios.get('/api/auto-update/check');
      setCurrentVersion(response.data.currentVersion);
      setLatestVersion(response.data.latestVersion);
      setUpdateAvailable(response.data.updateAvailable);

      if (response.data.updateAvailable) {
        message.info(`发现新版本: ${response.data.latestVersion}`);
      } else {
        message.success('当前已是最新版本');
      }
    } catch (error) {
      message.error('检查更新失败');
      console.error(error);
    }
  }, []);

  // 保存策略配置
  const saveStrategy = async (values: UpdateStrategy) => {
    try {
      setLoading(true);
      await axios.post('/api/auto-update/strategy', values);
      setStrategy(values);
      message.success('更新策略保存成功');
    } catch (error) {
      message.error('保存更新策略失败');
      console.error(error);
    } finally {
      setLoading(false);
    }
  };

  // 手动触发更新
  const triggerUpdate = async () => {
    try {
      setUpdating(true);
      setProgressModalVisible(true);

      const response = await axios.post('/api/auto-update/trigger');
      const updateId = response.data.updateId;

      // 启动进度轮询
      const pollInterval = setInterval(async () => {
        try {
          const progressResponse = await axios.get(`/api/auto-update/progress/${updateId}`);
          const progressData = progressResponse.data;

          setProgress(progressData);

          if (progressData.status === 'completed' || progressData.status === 'failed') {
            clearInterval(pollInterval);
            setUpdating(false);

            if (progressData.status === 'completed') {
              message.success('更新完成');
              loadHistory();
              checkUpdate();
            } else {
              message.error('更新失败: ' + progressData.message);
            }
          }
        } catch (error) {
          console.error('获取进度失败', error);
        }
      }, 1000);

    } catch (error) {
      message.error('触发更新失败');
      console.error(error);
      setUpdating(false);
      setProgressModalVisible(false);
    }
  };

  // 回滚到指定版本
  const rollbackToVersion = async (historyId: string) => {
    Modal.confirm({
      title: '确认回滚',
      content: '确定要回滚到此版本吗？系统将重启。',
      onOk: async () => {
        try {
          await axios.post(`/api/auto-update/rollback/${historyId}`);
          message.success('回滚成功，系统正在重启');
          setTimeout(() => {
            window.location.reload();
          }, 3000);
        } catch (error) {
          message.error('回滚失败');
          console.error(error);
        }
      },
    });
  };

  // WebSocket实时更新进度
  useEffect(() => {
    const ws = new WebSocket(`ws://${window.location.host}/api/auto-update/progress-ws`);

    ws.onmessage = (event) => {
      const data = JSON.parse(event.data);
      setProgress(data);

      if (data.status === 'completed' || data.status === 'failed') {
        setUpdating(false);
        if (data.status === 'completed') {
          loadHistory();
          checkUpdate();
        }
      }
    };

    ws.onerror = (error) => {
      console.error('WebSocket error:', error);
    };

    return () => {
      ws.close();
    };
  }, [loadHistory, checkUpdate]);

  useEffect(() => {
    loadStrategy();
    loadHistory();
    checkUpdate();

    // 定期检查更新
    const checkInterval = setInterval(checkUpdate, 300000); // 5分钟

    return () => clearInterval(checkInterval);
  }, [loadStrategy, loadHistory, checkUpdate]);

  const historyColumns: ColumnsType<UpdateHistory> = [
    {
      title: '版本',
      dataIndex: 'version',
      key: 'version',
      width: 120,
      render: (version: string) => <Tag color="blue">{version}</Tag>,
    },
    {
      title: '状态',
      dataIndex: 'status',
      key: 'status',
      width: 100,
      render: (status: string) => {
        const statusConfig = {
          success: { color: 'success', icon: <CheckCircleOutlined />, text: '成功' },
          failed: { color: 'error', icon: <CloseCircleOutlined />, text: '失败' },
          running: { color: 'processing', icon: <SyncOutlined spin />, text: '进行中' },
          pending: { color: 'default', icon: <ClockCircleOutlined />, text: '等待中' },
          rollback: { color: 'warning', icon: <HistoryOutlined />, text: '已回滚' },
        };
        const config = statusConfig[status as keyof typeof statusConfig];
        return (
          <Tag color={config.color} icon={config.icon}>
            {config.text}
          </Tag>
        );
      },
    },
    {
      title: '开始时间',
      dataIndex: 'startTime',
      key: 'startTime',
      width: 180,
    },
    {
      title: '耗时',
      dataIndex: 'duration',
      key: 'duration',
      width: 100,
      render: (duration: number) => duration ? `${(duration / 1000).toFixed(1)}s` : '-',
    },
    {
      title: '进度',
      dataIndex: 'progress',
      key: 'progress',
      width: 120,
      render: (progress: number, record: UpdateHistory) => (
        <Progress
          percent={progress}
          size="small"
          status={record.status === 'failed' ? 'exception' : record.status === 'success' ? 'success' : 'active'}
        />
      ),
    },
    {
      title: '影响服务',
      dataIndex: 'affectedServices',
      key: 'affectedServices',
      width: 100,
      render: (count: number) => <Badge count={count} showZero color="blue" />,
    },
    {
      title: '触发方式',
      dataIndex: 'triggeredBy',
      key: 'triggeredBy',
      width: 120,
    },
    {
      title: '详情',
      dataIndex: 'details',
      key: 'details',
      ellipsis: true,
      render: (details: string, record: UpdateHistory) => (
        <Tooltip title={record.errorMessage || details}>
          <Text ellipsis>{details}</Text>
        </Tooltip>
      ),
    },
    {
      title: '操作',
      key: 'action',
      width: 100,
      fixed: 'right',
      render: (_: any, record: UpdateHistory) => (
        <Space>
          {record.status === 'success' && (
            <Button
              type="link"
              size="small"
              onClick={() => rollbackToVersion(record.id)}
            >
              回滚
            </Button>
          )}
        </Space>
      ),
    },
  ];

  const getStatusIcon = (status: string) => {
    const icons = {
      idle: <ClockCircleOutlined style={{ fontSize: 48, color: '#8c8c8c' }} />,
      checking: <SyncOutlined spin style={{ fontSize: 48, color: '#1890ff' }} />,
      downloading: <SyncOutlined spin style={{ fontSize: 48, color: '#1890ff' }} />,
      installing: <SyncOutlined spin style={{ fontSize: 48, color: '#1890ff' }} />,
      verifying: <SyncOutlined spin style={{ fontSize: 48, color: '#1890ff' }} />,
      restarting: <SyncOutlined spin style={{ fontSize: 48, color: '#1890ff' }} />,
      completed: <CheckCircleOutlined style={{ fontSize: 48, color: '#52c41a' }} />,
      failed: <CloseCircleOutlined style={{ fontSize: 48, color: '#ff4d4f' }} />,
    };
    return icons[status as keyof typeof icons] || icons.idle;
  };

  return (
    <div style={{ padding: '24px', background: '#f0f2f5', minHeight: '100vh' }}>
      <Space direction="vertical" size="large" style={{ width: '100%' }}>
        {/* 页面标题和统计 */}
        <Card>
          <Row gutter={16} align="middle">
            <Col flex="auto">
              <Title level={2} style={{ margin: 0 }}>
                <ThunderboltOutlined /> 自动更新管理
              </Title>
              <Paragraph type="secondary" style={{ marginBottom: 0, marginTop: 8 }}>
                高性能生产级配置 | 当前版本: {currentVersion}
                {updateAvailable && <Tag color="orange" style={{ marginLeft: 8 }}>有更新可用: {latestVersion}</Tag>}
              </Paragraph>
            </Col>
            <Col>
              <Space>
                <Button icon={<SyncOutlined />} onClick={checkUpdate}>
                  检查更新
                </Button>
                <Button
                  type="primary"
                  icon={<PlayCircleOutlined />}
                  onClick={triggerUpdate}
                  loading={updating}
                  disabled={!updateAvailable}
                >
                  立即更新
                </Button>
              </Space>
            </Col>
          </Row>
        </Card>

        {/* 统计信息 */}
        <Row gutter={16}>
          <Col span={6}>
            <Card>
              <Statistic
                title="总更新次数"
                value={statistics.totalUpdates}
                prefix={<HistoryOutlined />}
              />
            </Card>
          </Col>
          <Col span={6}>
            <Card>
              <Statistic
                title="成功率"
                value={statistics.successRate}
                precision={1}
                suffix="%"
                valueStyle={{ color: statistics.successRate >= 95 ? '#3f8600' : '#cf1322' }}
                prefix={<CheckCircleOutlined />}
              />
            </Card>
          </Col>
          <Col span={6}>
            <Card>
              <Statistic
                title="平均耗时"
                value={statistics.avgDuration}
                precision={1}
                suffix="秒"
                prefix={<ClockCircleOutlined />}
              />
            </Card>
          </Col>
          <Col span={6}>
            <Card>
              <Statistic
                title="最后更新"
                value={statistics.lastUpdateTime || '从未'}
                valueStyle={{ fontSize: 16 }}
              />
            </Card>
          </Col>
        </Row>

        {/* 更新策略配置 */}
        <Card
          title={
            <Space>
              <SettingOutlined />
              <span>更新策略配置</span>
              <Tag color="red">高性能模式</Tag>
            </Space>
          }
        >
          <Form
            form={form}
            layout="vertical"
            initialValues={strategy}
            onFinish={saveStrategy}
          >
            <Row gutter={16}>
              <Col span={8}>
                <Form.Item
                  name="enabled"
                  label="启用自动更新"
                  valuePropName="checked"
                >
                  <Switch />
                </Form.Item>
              </Col>
              <Col span={8}>
                <Form.Item name="mode" label="更新模式">
                  <Select>
                    <Option value="auto">自动更新</Option>
                    <Option value="manual">手动更新</Option>
                    <Option value="scheduled">定时更新</Option>
                  </Select>
                </Form.Item>
              </Col>
              <Col span={8}>
                <Form.Item
                  name="cronExpression"
                  label={
                    <Space>
                      定时表达式
                      <Tooltip title="示例: 0 2 * * * (每天凌晨2点)">
                        <InfoCircleOutlined />
                      </Tooltip>
                    </Space>
                  }
                >
                  <Input placeholder="0 2 * * *" />
                </Form.Item>
              </Col>
            </Row>

            <Row gutter={16}>
              <Col span={12}>
                <Form.Item name="updateSource" label="更新源地址">
                  <Input placeholder="https://updates.example.com" />
                </Form.Item>
              </Col>
              <Col span={12}>
                <Form.Item name="checkInterval" label="检查间隔(秒)">
                  <Input type="number" placeholder="3600" />
                </Form.Item>
              </Col>
            </Row>

            <Divider orientation="left">高性能配置</Divider>

            <Row gutter={16}>
              <Col span={6}>
                <Form.Item name="maxConcurrent" label="最大并发数">
                  <Input type="number" />
                </Form.Item>
              </Col>
              <Col span={6}>
                <Form.Item name="timeout" label="超时时间(毫秒)">
                  <Input type="number" />
                </Form.Item>
              </Col>
              <Col span={6}>
                <Form.Item name="retryAttempts" label="重试次数">
                  <Input type="number" />
                </Form.Item>
              </Col>
              <Col span={6}>
                <Form.Item name="batchSize" label="批处理大小">
                  <Input type="number" />
                </Form.Item>
              </Col>
            </Row>

            <Row gutter={16}>
              <Col span={6}>
                <Form.Item name="connectionPoolSize" label="连接池大小">
                  <Input type="number" />
                </Form.Item>
              </Col>
              <Col span={6}>
                <Form.Item name="maxSockets" label="最大Socket数">
                  <Input type="number" />
                </Form.Item>
              </Col>
              <Col span={6}>
                <Form.Item name="parallelDownloads" label="并行下载数">
                  <Input type="number" />
                </Form.Item>
              </Col>
              <Col span={6}>
                <Form.Item name="memoryLimit" label="内存限制">
                  <Input placeholder="8GB" />
                </Form.Item>
              </Col>
            </Row>

            <Divider orientation="left">更新选项</Divider>

            <Row gutter={16}>
              <Col span={6}>
                <Form.Item name="autoRestart" label="自动重启" valuePropName="checked">
                  <Switch />
                </Form.Item>
              </Col>
              <Col span={6}>
                <Form.Item name="backupBeforeUpdate" label="更新前备份" valuePropName="checked">
                  <Switch />
                </Form.Item>
              </Col>
              <Col span={6}>
                <Form.Item name="rollbackOnFailure" label="失败回滚" valuePropName="checked">
                  <Switch />
                </Form.Item>
              </Col>
              <Col span={6}>
                <Form.Item name="enableHttp2" label="启用HTTP/2" valuePropName="checked">
                  <Switch />
                </Form.Item>
              </Col>
            </Row>

            <Row gutter={16}>
              <Col span={6}>
                <Form.Item name="enableCompression" label="启用压缩" valuePropName="checked">
                  <Switch />
                </Form.Item>
              </Col>
              <Col span={6}>
                <Form.Item name="prefetchEnabled" label="预取资源" valuePropName="checked">
                  <Switch />
                </Form.Item>
              </Col>
              <Col span={6}>
                <Form.Item name="notifyOnSuccess" label="成功通知" valuePropName="checked">
                  <Switch />
                </Form.Item>
              </Col>
              <Col span={6}>
                <Form.Item name="notifyOnFailure" label="失败通知" valuePropName="checked">
                  <Switch />
                </Form.Item>
              </Col>
            </Row>

            <Form.Item>
              <Space>
                <Button type="primary" htmlType="submit" loading={loading}>
                  保存配置
                </Button>
                <Button onClick={() => form.resetFields()}>
                  重置
                </Button>
                <Button onClick={() => form.setFieldsValue(HIGH_PERFORMANCE_CONFIG)}>
                  应用高性能配置
                </Button>
              </Space>
            </Form.Item>
          </Form>
        </Card>

        {/* 更新历史 */}
        <Card
          title={
            <Space>
              <HistoryOutlined />
              <span>更新历史</span>
            </Space>
          }
          extra={
            <Button icon={<SyncOutlined />} onClick={loadHistory}>
              刷新
            </Button>
          }
        >
          <Table
            columns={historyColumns}
            dataSource={history}
            rowKey="id"
            pagination={{ pageSize: 10 }}
            scroll={{ x: 1200 }}
          />
        </Card>
      </Space>

      {/* 更新进度弹窗 */}
      <Modal
        title="更新进度"
        open={progressModalVisible}
        onCancel={() => !updating && setProgressModalVisible(false)}
        footer={null}
        width={700}
        closable={!updating}
        maskClosable={false}
      >
        <Space direction="vertical" size="large" style={{ width: '100%' }}>
          <div style={{ textAlign: 'center' }}>
            {getStatusIcon(progress.status)}
            <Title level={4} style={{ marginTop: 16 }}>
              {progress.message || '准备更新...'}
            </Title>
          </div>

          <Progress
            percent={progress.progress}
            status={progress.status === 'failed' ? 'exception' : 'active'}
            strokeColor={{
              '0%': '#108ee9',
              '100%': '#87d068',
            }}
          />

          {progress.currentStep && (
            <Card size="small">
              <Text strong>当前步骤:</Text> {progress.currentStep}
              <Progress
                percent={progress.currentStepProgress}
                size="small"
                style={{ marginTop: 8 }}
              />
            </Card>
          )}

          {progress.details.length > 0 && (
            <Card size="small" title="详细日志">
              <Timeline mode="left">
                {progress.details.map((detail, index) => (
                  <Timeline.Item key={index}>
                    <Text style={{ fontSize: 12 }}>{detail}</Text>
                  </Timeline.Item>
                ))}
              </Timeline>
            </Card>
          )}
        </Space>
      </Modal>
    </div>
  );
};

export default AutoUpdate;
