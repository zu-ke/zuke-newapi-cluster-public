import React, { useEffect, useRef, useState } from 'react';
import * as echarts from 'echarts';

interface ServerStatus {
  id: string;
  name: string;
  ip: string;
  port: number;
  status: 'online' | 'offline' | 'warning';
  cpu: number;
  memory: number;
  connections: number;
  responseTime: number;
  weight: number;
}

interface AlertEvent {
  id: string;
  timestamp: number;
  level: 'info' | 'warning' | 'error' | 'critical';
  message: string;
  serverId?: string;
}

interface PerformanceData {
  timestamp: number;
  throughput: number;
  responseTime: number;
  errorRate: number;
}

const Dashboard: React.FC = () => {
  const [servers, setServers] = useState<ServerStatus[]>([]);
  const [alerts, setAlerts] = useState<AlertEvent[]>([]);
  const [performanceData, setPerformanceData] = useState<PerformanceData[]>([]);
  const [connected, setConnected] = useState(false);

  const throughputChartRef = useRef<HTMLDivElement>(null);
  const responseTimeChartRef = useRef<HTMLDivElement>(null);
  const trafficChartRef = useRef<HTMLDivElement>(null);

  const throughputChartInstance = useRef<echarts.ECharts | null>(null);
  const responseTimeChartInstance = useRef<echarts.ECharts | null>(null);
  const trafficChartInstance = useRef<echarts.ECharts | null>(null);

  const wsRef = useRef<WebSocket | null>(null);

  // WebSocket connection with auto-reconnect
  useEffect(() => {
    const connectWebSocket = () => {
      const proto = window.location.protocol === 'https:' ? 'wss' : 'ws';
      const wsUrl = import.meta.env.VITE_WS_URL || `${proto}://${window.location.host}/api/ws`;
      const ws = new WebSocket(wsUrl);

      ws.onopen = () => {
        console.log('WebSocket connected');
        setConnected(true);
      };

      ws.onmessage = (event) => {
        try {
          const data = JSON.parse(event.data);

          if (data.type === 'servers') {
            setServers(data.payload);
          } else if (data.type === 'alert') {
            setAlerts(prev => [data.payload, ...prev].slice(0, 50));
          } else if (data.type === 'performance') {
            setPerformanceData(prev => [...prev, data.payload].slice(-100));
          }
        } catch (error) {
          console.error('Failed to parse WebSocket message:', error);
        }
      };

      ws.onerror = (error) => {
        console.error('WebSocket error:', error);
      };

      ws.onclose = () => {
        console.log('WebSocket disconnected');
        setConnected(false);
        setTimeout(connectWebSocket, 3000);
      };

      wsRef.current = ws;
    };

    connectWebSocket();

    return () => {
      if (wsRef.current) {
        wsRef.current.close();
      }
    };
  }, []);

  // Initialize throughput chart
  useEffect(() => {
    if (!throughputChartRef.current) return;

    const chart = echarts.init(throughputChartRef.current, 'dark', {
      renderer: 'canvas',
      useDirtyRect: true
    });

    const option: echarts.EChartsOption = {
      backgroundColor: 'transparent',
      title: {
        text: '实时吞吐量',
        textStyle: { color: '#fff', fontSize: 16, fontWeight: 'normal' }
      },
      tooltip: {
        trigger: 'axis',
        axisPointer: { type: 'line' }
      },
      grid: {
        left: '3%',
        right: '4%',
        bottom: '3%',
        top: '15%',
        containLabel: true
      },
      xAxis: {
        type: 'category',
        boundaryGap: false,
        data: [],
        axisLine: { lineStyle: { color: '#4B5563' } },
        axisLabel: { color: '#9CA3AF' }
      },
      yAxis: {
        type: 'value',
        name: 'req/s',
        axisLine: { lineStyle: { color: '#4B5563' } },
        axisLabel: { color: '#9CA3AF' },
        splitLine: { lineStyle: { color: '#374151' } }
      },
      series: [{
        name: '吞吐量',
        type: 'line',
        smooth: true,
        symbol: 'none',
        sampling: 'lttb',
        itemStyle: { color: '#3B82F6' },
        areaStyle: {
          color: new echarts.graphic.LinearGradient(0, 0, 0, 1, [
            { offset: 0, color: 'rgba(59, 130, 246, 0.5)' },
            { offset: 1, color: 'rgba(59, 130, 246, 0.05)' }
          ])
        },
        data: []
      }]
    };

    chart.setOption(option);
    throughputChartInstance.current = chart;

    const handleResize = () => chart.resize();
    window.addEventListener('resize', handleResize);

    return () => {
      window.removeEventListener('resize', handleResize);
      chart.dispose();
    };
  }, []);

  // Initialize response time chart
  useEffect(() => {
    if (!responseTimeChartRef.current) return;

    const chart = echarts.init(responseTimeChartRef.current, 'dark', {
      renderer: 'canvas',
      useDirtyRect: true
    });

    const option: echarts.EChartsOption = {
      backgroundColor: 'transparent',
      title: {
        text: '响应时间',
        textStyle: { color: '#fff', fontSize: 16, fontWeight: 'normal' }
      },
      tooltip: {
        trigger: 'axis',
        axisPointer: { type: 'line' }
      },
      grid: {
        left: '3%',
        right: '4%',
        bottom: '3%',
        top: '15%',
        containLabel: true
      },
      xAxis: {
        type: 'category',
        boundaryGap: false,
        data: [],
        axisLine: { lineStyle: { color: '#4B5563' } },
        axisLabel: { color: '#9CA3AF' }
      },
      yAxis: {
        type: 'value',
        name: 'ms',
        axisLine: { lineStyle: { color: '#4B5563' } },
        axisLabel: { color: '#9CA3AF' },
        splitLine: { lineStyle: { color: '#374151' } }
      },
      series: [{
        name: '响应时间',
        type: 'line',
        smooth: true,
        symbol: 'none',
        sampling: 'lttb',
        itemStyle: { color: '#10B981' },
        areaStyle: {
          color: new echarts.graphic.LinearGradient(0, 0, 0, 1, [
            { offset: 0, color: 'rgba(16, 185, 129, 0.5)' },
            { offset: 1, color: 'rgba(16, 185, 129, 0.05)' }
          ])
        },
        data: []
      }]
    };

    chart.setOption(option);
    responseTimeChartInstance.current = chart;

    const handleResize = () => chart.resize();
    window.addEventListener('resize', handleResize);

    return () => {
      window.removeEventListener('resize', handleResize);
      chart.dispose();
    };
  }, []);

  // Initialize traffic distribution chart
  useEffect(() => {
    if (!trafficChartRef.current) return;

    const chart = echarts.init(trafficChartRef.current, 'dark', {
      renderer: 'canvas',
      useDirtyRect: true
    });

    const option: echarts.EChartsOption = {
      backgroundColor: 'transparent',
      title: {
        text: '流量分配',
        textStyle: { color: '#fff', fontSize: 16, fontWeight: 'normal' }
      },
      tooltip: {
        trigger: 'item',
        formatter: '{b}: {c} ({d}%)'
      },
      legend: {
        orient: 'vertical',
        right: '5%',
        top: 'center',
        textStyle: { color: '#9CA3AF' }
      },
      series: [{
        name: '流量分配',
        type: 'pie',
        radius: ['40%', '70%'],
        avoidLabelOverlap: true,
        itemStyle: {
          borderRadius: 8,
          borderColor: '#1F2937',
          borderWidth: 2
        },
        label: {
          show: true,
          color: '#E5E7EB'
        },
        emphasis: {
          label: {
            show: true,
            fontSize: 16,
            fontWeight: 'bold'
          }
        },
        data: []
      }]
    };

    chart.setOption(option);
    trafficChartInstance.current = chart;

    const handleResize = () => chart.resize();
    window.addEventListener('resize', handleResize);

    return () => {
      window.removeEventListener('resize', handleResize);
      chart.dispose();
    };
  }, []);

  // Update performance charts with new data
  useEffect(() => {
    if (!throughputChartInstance.current || !responseTimeChartInstance.current) return;
    if (performanceData.length === 0) return;

    const timeLabels = performanceData.map(d =>
      new Date(d.timestamp).toLocaleTimeString('zh-CN', {
        hour: '2-digit',
        minute: '2-digit',
        second: '2-digit'
      })
    );

    throughputChartInstance.current.setOption({
      xAxis: { data: timeLabels },
      series: [{ data: performanceData.map(d => d.throughput) }]
    });

    responseTimeChartInstance.current.setOption({
      xAxis: { data: timeLabels },
      series: [{ data: performanceData.map(d => d.responseTime) }]
    });
  }, [performanceData]);

  // Update traffic distribution chart when servers change
  useEffect(() => {
    if (!trafficChartInstance.current) return;
    if (servers.length === 0) return;

    const colors = ['#3B82F6', '#10B981', '#F59E0B', '#EF4444', '#8B5CF6', '#EC4899'];

    const pieData = servers
      .filter(s => s.status === 'online')
      .map((server, index) => ({
        name: server.name,
        value: server.connections,
        itemStyle: { color: colors[index % colors.length] }
      }));

    trafficChartInstance.current.setOption({
      series: [{ data: pieData }]
    });
  }, [servers]);

  const getStatusColor = (status: ServerStatus['status']) => {
    switch (status) {
      case 'online': return 'bg-green-500';
      case 'warning': return 'bg-yellow-500';
      case 'offline': return 'bg-red-500';
      default: return 'bg-gray-500';
    }
  };

  const getStatusText = (status: ServerStatus['status']) => {
    switch (status) {
      case 'online': return '在线';
      case 'warning': return '警告';
      case 'offline': return '离线';
      default: return '未知';
    }
  };

  const getAlertColor = (level: AlertEvent['level']) => {
    switch (level) {
      case 'info': return 'bg-blue-500';
      case 'warning': return 'bg-yellow-500';
      case 'error': return 'bg-orange-500';
      case 'critical': return 'bg-red-500';
      default: return 'bg-gray-500';
    }
  };

  const getAlertIcon = (level: AlertEvent['level']) => {
    switch (level) {
      case 'info': return 'ℹ️';
      case 'warning': return '⚠️';
      case 'error': return '❌';
      case 'critical': return '🔴';
      default: return '•';
    }
  };

  const formatTime = (timestamp: number) => {
    return new Date(timestamp).toLocaleString('zh-CN', {
      month: '2-digit',
      day: '2-digit',
      hour: '2-digit',
      minute: '2-digit',
      second: '2-digit'
    });
  };

  return (
    <div className="min-h-screen bg-gray-900 text-white p-6">
      <div className="max-w-[1920px] mx-auto">
        {/* Header */}
        <div className="flex items-center justify-between mb-6">
          <div>
            <h1 className="text-3xl font-bold">负载均衡监控面板</h1>
            <p className="text-gray-400 mt-1">实时监控系统性能与服务器状态</p>
          </div>
          <div className="flex items-center gap-2">
            <div className={`w-3 h-3 rounded-full ${connected ? 'bg-green-500 animate-pulse' : 'bg-red-500'}`} />
            <span className="text-sm text-gray-400">
              {connected ? '实时连接' : '连接断开'}
            </span>
          </div>
        </div>

        {/* Performance Charts */}
        <div className="grid grid-cols-1 lg:grid-cols-2 gap-6 mb-6">
          <div className="bg-gray-800 rounded-lg p-4 shadow-xl">
            <div ref={throughputChartRef} className="w-full h-80" />
          </div>
          <div className="bg-gray-800 rounded-lg p-4 shadow-xl">
            <div ref={responseTimeChartRef} className="w-full h-80" />
          </div>
        </div>

        {/* Middle Section: Servers and Traffic */}
        <div className="grid grid-cols-1 xl:grid-cols-3 gap-6 mb-6">
          {/* Server List */}
          <div className="xl:col-span-2 bg-gray-800 rounded-lg p-6 shadow-xl">
            <h2 className="text-xl font-semibold mb-4">服务器列表</h2>
            <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
              {servers.map(server => (
                <div
                  key={server.id}
                  className="bg-gray-700 rounded-lg p-4 hover:bg-gray-650 transition-colors"
                >
                  <div className="flex items-center justify-between mb-3">
                    <div className="flex items-center gap-3">
                      <div className={`w-3 h-3 rounded-full ${getStatusColor(server.status)}`} />
                      <h3 className="font-semibold text-lg">{server.name}</h3>
                    </div>
                    <span className="text-xs text-gray-400">{getStatusText(server.status)}</span>
                  </div>

                  <div className="text-sm text-gray-400 mb-3">
                    <div>{server.ip}:{server.port}</div>
                  </div>

                  <div className="grid grid-cols-2 gap-3 text-sm">
                    <div>
                      <div className="text-gray-400">CPU</div>
                      <div className="text-lg font-semibold">{server.cpu.toFixed(1)}%</div>
                    </div>
                    <div>
                      <div className="text-gray-400">内存</div>
                      <div className="text-lg font-semibold">{server.memory.toFixed(1)}%</div>
                    </div>
                    <div>
                      <div className="text-gray-400">连接数</div>
                      <div className="text-lg font-semibold">{server.connections}</div>
                    </div>
                    <div>
                      <div className="text-gray-400">响应时间</div>
                      <div className="text-lg font-semibold">{server.responseTime}ms</div>
                    </div>
                  </div>

                  <div className="mt-3 pt-3 border-t border-gray-600">
                    <div className="flex items-center justify-between text-sm">
                      <span className="text-gray-400">权重</span>
                      <span className="font-semibold">{server.weight}</span>
                    </div>
                  </div>
                </div>
              ))}

              {servers.length === 0 && (
                <div className="col-span-2 text-center py-12 text-gray-500">
                  <div className="text-4xl mb-2">📊</div>
                  <div>暂无服务器数据</div>
                </div>
              )}
            </div>
          </div>

          {/* Traffic Distribution */}
          <div className="bg-gray-800 rounded-lg p-6 shadow-xl">
            <div ref={trafficChartRef} className="w-full h-full min-h-[400px]" />
          </div>
        </div>

        {/* Alert Timeline */}
        <div className="bg-gray-800 rounded-lg p-6 shadow-xl">
          <h2 className="text-xl font-semibold mb-4">告警事件</h2>
          <div className="space-y-3 max-h-96 overflow-y-auto scrollbar-thin scrollbar-thumb-gray-600 scrollbar-track-gray-700">
            {alerts.map(alert => (
              <div
                key={alert.id}
                className="bg-gray-700 rounded-lg p-4 hover:bg-gray-650 transition-colors"
              >
                <div className="flex items-start gap-3">
                  <div className={`w-2 h-2 rounded-full mt-2 ${getAlertColor(alert.level)}`} />
                  <div className="flex-1">
                    <div className="flex items-center justify-between mb-1">
                      <span className="font-medium">{getAlertIcon(alert.level)} {alert.message}</span>
                      <span className="text-xs text-gray-400">{formatTime(alert.timestamp)}</span>
                    </div>
                    {alert.serverId && (
                      <div className="text-sm text-gray-400">
                        服务器: {servers.find(s => s.id === alert.serverId)?.name || alert.serverId}
                      </div>
                    )}
                  </div>
                </div>
              </div>
            ))}

            {alerts.length === 0 && (
              <div className="text-center py-12 text-gray-500">
                <div className="text-4xl mb-2">✅</div>
                <div>暂无告警事件</div>
              </div>
            )}
          </div>
        </div>
      </div>
    </div>
  );
};

export default Dashboard;
