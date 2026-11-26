import React, { useState, useEffect } from 'react';

interface Server {
  id: number;
  name: string;
  host: string;
  port: number;
  username: string;
  password?: string;
  ssh_key?: string;
  status: string;
  version: string;
  created_at: string;
  updated_at: string;
}

export default function Servers() {
  const [servers, setServers] = useState<Server[]>([]);
  const [showModal, setShowModal] = useState(false);
  const [editingServer, setEditingServer] = useState<Server | null>(null);
  const [deployLogs, setDeployLogs] = useState<{ [key: number]: string[] }>({});
  const [deployingServers, setDeployingServers] = useState<Set<number>>(new Set());

  const [formData, setFormData] = useState({
    name: '',
    host: '',
    port: 22,
    username: 'root',
    password: '',
    ssh_key: '',
    auth_method: 'password' as 'password' | 'key'
  });

  useEffect(() => {
    fetchServers();

    const websocket = new WebSocket('ws://localhost:8080/ws/servers');
    websocket.onmessage = (event) => {
      const data = JSON.parse(event.data);
      if (data.type === 'server_status') {
        setServers(prev => prev.map(s =>
          s.id === data.server_id ? { ...s, status: data.status } : s
        ));
      } else if (data.type === 'deploy_log') {
        setDeployLogs(prev => ({
          ...prev,
          [data.server_id]: [...(prev[data.server_id] || []), data.message]
        }));
      } else if (data.type === 'deploy_complete') {
        setDeployingServers(prev => {
          const next = new Set(prev);
          next.delete(data.server_id);
          return next;
        });
      }
    };

    return () => {
      websocket?.close();
    };
  }, []);

  const fetchServers = async () => {
    try {
      const response = await fetch('http://localhost:8080/api/servers');
      const data = await response.json();
      setServers(data.data || []);
    } catch (error) {
      console.error('获取服务器列表失败:', error);
    }
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();

    const payload = {
      name: formData.name,
      host: formData.host,
      port: formData.port,
      username: formData.username,
      ...(formData.auth_method === 'password'
        ? { password: formData.password }
        : { ssh_key: formData.ssh_key }
      )
    };

    try {
      const url = editingServer
        ? `http://localhost:8080/api/servers/${editingServer.id}`
        : 'http://localhost:8080/api/servers';

      const response = await fetch(url, {
        method: editingServer ? 'PUT' : 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(payload)
      });

      if (response.ok) {
        fetchServers();
        closeModal();
      } else {
        const error = await response.json();
        alert(error.error || '操作失败');
      }
    } catch (error) {
      console.error('操作失败:', error);
      alert('操作失败，请检查网络连接');
    }
  };

  const handleDelete = async (id: number) => {
    if (!confirm('确认删除此服务器？这将删除服务器上的所有实例。')) {
      return;
    }

    try {
      const response = await fetch(`http://localhost:8080/api/servers/${id}`, {
        method: 'DELETE'
      });

      if (response.ok) {
        fetchServers();
      } else {
        const error = await response.json();
        alert(error.error || '删除失败');
      }
    } catch (error) {
      console.error('删除失败:', error);
      alert('删除失败，请检查网络连接');
    }
  };

  const handleDeploy = async (serverId: number) => {
    if (!confirm('确认在此服务器上部署 New API？\n\n系统将使用高性能配置部署，包括：\n- 数据库连接池: 200 连接\n- Redis 连接池: 500 连接\n- 工作池: 1000 并发\n- 请求队列: 10000\n- 启用缓存、压缩、限流等优化')) {
      return;
    }

    setDeployingServers(prev => new Set(prev).add(serverId));
    setDeployLogs(prev => ({ ...prev, [serverId]: ['[部署] 开始部署...'] }));

    try {
      const response = await fetch(`http://localhost:8080/api/servers/${serverId}/deploy`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          use_high_performance_config: true,
          project_name: 'new-api',
          remote_path: '/opt/new-api'
        })
      });

      if (!response.ok) {
        const error = await response.json();
        alert(error.error || '部署失败');
        setDeployingServers(prev => {
          const next = new Set(prev);
          next.delete(serverId);
          return next;
        });
      }
    } catch (error) {
      console.error('部署失败:', error);
      alert('部署失败，请检查网络连接');
      setDeployingServers(prev => {
        const next = new Set(prev);
        next.delete(serverId);
        return next;
      });
    }
  };

  const openAddModal = () => {
    setEditingServer(null);
    setFormData({
      name: '',
      host: '',
      port: 22,
      username: 'root',
      password: '',
      ssh_key: '',
      auth_method: 'password'
    });
    setShowModal(true);
  };

  const openEditModal = (server: Server) => {
    setEditingServer(server);
    setFormData({
      name: server.name,
      host: server.host,
      port: server.port,
      username: server.username,
      password: '',
      ssh_key: server.ssh_key || '',
      auth_method: server.ssh_key ? 'key' : 'password'
    });
    setShowModal(true);
  };

  const closeModal = () => {
    setShowModal(false);
    setEditingServer(null);
  };

  const getStatusColor = (status: string) => {
    switch (status) {
      case 'healthy':
        return 'bg-green-100 text-green-800';
      case 'unhealthy':
        return 'bg-yellow-100 text-yellow-800';
      case 'offline':
        return 'bg-red-100 text-red-800';
      default:
        return 'bg-gray-100 text-gray-800';
    }
  };

  const getStatusText = (status: string) => {
    const map: { [key: string]: string } = {
      healthy: '健康',
      unhealthy: '异常',
      offline: '离线',
      unknown: '未知'
    };
    return map[status] || status;
  };

  return (
    <div className="p-6 bg-gray-50 min-h-screen">
      <div className="mb-6 flex items-center justify-between">
        <div>
          <h1 className="text-2xl font-bold text-gray-900">服务器管理</h1>
          <p className="text-gray-600 mt-1">管理 New API 部署服务器的 SSH 配置和部署</p>
        </div>
        <button
          onClick={openAddModal}
          className="px-4 py-2 bg-blue-600 text-white rounded-lg hover:bg-blue-700 transition-colors"
        >
          + 添加服务器
        </button>
      </div>

      <div className="bg-white rounded-lg shadow">
        <div className="overflow-x-auto">
          <table className="w-full">
            <thead>
              <tr className="border-b border-gray-200 bg-gray-50">
                <th className="px-6 py-4 text-left text-sm font-semibold text-gray-900">服务器名称</th>
                <th className="px-6 py-4 text-left text-sm font-semibold text-gray-900">主机地址</th>
                <th className="px-6 py-4 text-left text-sm font-semibold text-gray-900">SSH 端口</th>
                <th className="px-6 py-4 text-left text-sm font-semibold text-gray-900">用户名</th>
                <th className="px-6 py-4 text-left text-sm font-semibold text-gray-900">认证方式</th>
                <th className="px-6 py-4 text-left text-sm font-semibold text-gray-900">状态</th>
                <th className="px-6 py-4 text-left text-sm font-semibold text-gray-900">版本</th>
                <th className="px-6 py-4 text-left text-sm font-semibold text-gray-900">操作</th>
              </tr>
            </thead>
            <tbody>
              {servers.length === 0 ? (
                <tr>
                  <td colSpan={8} className="px-6 py-12 text-center text-gray-500">
                    暂无服务器，点击右上��"添加服务器"开始配置
                  </td>
                </tr>
              ) : (
                servers.map((server) => (
                  <tr key={server.id} className="border-b border-gray-100 hover:bg-gray-50">
                    <td className="px-6 py-4">
                      <div className="font-medium text-gray-900">{server.name}</div>
                      <div className="text-sm text-gray-500">{server.created_at.split('T')[0]}</div>
                    </td>
                    <td className="px-6 py-4 text-gray-700">{server.host}</td>
                    <td className="px-6 py-4 text-gray-700">{server.port}</td>
                    <td className="px-6 py-4 text-gray-700">{server.username}</td>
                    <td className="px-6 py-4">
                      <span className="text-sm text-gray-600">
                        {server.ssh_key ? '密钥' : '密码'}
                      </span>
                    </td>
                    <td className="px-6 py-4">
                      <span className={`px-3 py-1 rounded-full text-xs font-medium ${getStatusColor(server.status)}`}>
                        {getStatusText(server.status)}
                      </span>
                    </td>
                    <td className="px-6 py-4">
                      <span className="text-sm text-gray-600">
                        {server.version || '-'}
                      </span>
                    </td>
                    <td className="px-6 py-4">
                      <div className="flex items-center gap-2">
                        <button
                          onClick={() => handleDeploy(server.id)}
                          disabled={deployingServers.has(server.id)}
                          className="px-3 py-1 bg-green-600 text-white rounded text-sm hover:bg-green-700 transition-colors disabled:bg-gray-400 disabled:cursor-not-allowed"
                        >
                          {deployingServers.has(server.id) ? '部署中...' : '一键部署'}
                        </button>
                        <button
                          onClick={() => openEditModal(server)}
                          className="px-3 py-1 bg-blue-600 text-white rounded text-sm hover:bg-blue-700 transition-colors"
                        >
                          编辑
                        </button>
                        <button
                          onClick={() => handleDelete(server.id)}
                          className="px-3 py-1 bg-red-600 text-white rounded text-sm hover:bg-red-700 transition-colors"
                        >
                          删除
                        </button>
                      </div>
                    </td>
                  </tr>
                ))
              )}
            </tbody>
          </table>
        </div>
      </div>

      {Object.entries(deployLogs).map(([serverIdStr, logs]) => {
        const serverId = parseInt(serverIdStr);
        const server = servers.find(s => s.id === serverId);
        if (!server || logs.length === 0) return null;

        return (
          <div key={serverId} className="mt-6 bg-white rounded-lg shadow">
            <div className="px-6 py-4 border-b border-gray-200 flex items-center justify-between">
              <h2 className="text-lg font-semibold">
                部署日志 - {server.name}
              </h2>
              <button
                onClick={() => setDeployLogs(prev => {
                  const next = { ...prev };
                  delete next[serverId];
                  return next;
                })}
                className="text-gray-500 hover:text-gray-700"
              >
                ✕
              </button>
            </div>
            <div className="p-6 bg-gray-900 text-gray-100 font-mono text-sm max-h-96 overflow-y-auto">
              {logs.map((log, index) => (
                <div key={index} className="mb-1">
                  {log}
                </div>
              ))}
              {deployingServers.has(serverId) && (
                <div className="mt-2 text-yellow-400">⏳ 正在部署...</div>
              )}
            </div>
          </div>
        );
      })}

      {showModal && (
        <div className="fixed inset-0 bg-black bg-opacity-50 flex items-center justify-center p-4 z-50">
          <div className="bg-white rounded-lg shadow-xl w-full max-w-2xl max-h-[90vh] overflow-y-auto">
            <div className="px-6 py-4 border-b border-gray-200 flex items-center justify-between sticky top-0 bg-white">
              <h2 className="text-xl font-semibold">
                {editingServer ? '编辑服务器' : '添加服务器'}
              </h2>
              <button
                onClick={closeModal}
                className="text-gray-500 hover:text-gray-700"
              >
                ✕
              </button>
            </div>

            <form onSubmit={handleSubmit} className="p-6 space-y-4">
              <div>
                <label className="block text-sm font-medium text-gray-700 mb-2">
                  服务器名称 *
                </label>
                <input
                  type="text"
                  value={formData.name}
                  onChange={(e) => setFormData({ ...formData, name: e.target.value })}
                  placeholder="例如: 生产服务器-01"
                  required
                  className="w-full px-3 py-2 border border-gray-300 rounded-lg focus:ring-2 focus:ring-blue-500 focus:border-transparent"
                />
              </div>

              <div className="grid grid-cols-2 gap-4">
                <div>
                  <label className="block text-sm font-medium text-gray-700 mb-2">
                    主机地址 *
                  </label>
                  <input
                    type="text"
                    value={formData.host}
                    onChange={(e) => setFormData({ ...formData, host: e.target.value })}
                    placeholder="例如: 192.168.1.100"
                    required
                    className="w-full px-3 py-2 border border-gray-300 rounded-lg focus:ring-2 focus:ring-blue-500 focus:border-transparent"
                  />
                </div>

                <div>
                  <label className="block text-sm font-medium text-gray-700 mb-2">
                    SSH 端口 *
                  </label>
                  <input
                    type="number"
                    value={formData.port}
                    onChange={(e) => setFormData({ ...formData, port: parseInt(e.target.value) })}
                    required
                    className="w-full px-3 py-2 border border-gray-300 rounded-lg focus:ring-2 focus:ring-blue-500 focus:border-transparent"
                  />
                </div>
              </div>

              <div>
                <label className="block text-sm font-medium text-gray-700 mb-2">
                  用户名 *
                </label>
                <input
                  type="text"
                  value={formData.username}
                  onChange={(e) => setFormData({ ...formData, username: e.target.value })}
                  required
                  className="w-full px-3 py-2 border border-gray-300 rounded-lg focus:ring-2 focus:ring-blue-500 focus:border-transparent"
                />
              </div>

              <div>
                <label className="block text-sm font-medium text-gray-700 mb-3">
                  认证方式 *
                </label>
                <div className="flex gap-4 mb-3">
                  <label className="flex items-center">
                    <input
                      type="radio"
                      value="password"
                      checked={formData.auth_method === 'password'}
                      onChange={() => setFormData({ ...formData, auth_method: 'password' })}
                      className="mr-2"
                    />
                    <span className="text-sm text-gray-700">密码</span>
                  </label>
                  <label className="flex items-center">
                    <input
                      type="radio"
                      value="key"
                      checked={formData.auth_method === 'key'}
                      onChange={() => setFormData({ ...formData, auth_method: 'key' })}
                      className="mr-2"
                    />
                    <span className="text-sm text-gray-700">SSH 密钥</span>
                  </label>
                </div>

                {formData.auth_method === 'password' ? (
                  <input
                    type="password"
                    value={formData.password}
                    onChange={(e) => setFormData({ ...formData, password: e.target.value })}
                    placeholder="输入 SSH 密码"
                    required={!editingServer}
                    className="w-full px-3 py-2 border border-gray-300 rounded-lg focus:ring-2 focus:ring-blue-500 focus:border-transparent"
                  />
                ) : (
                  <textarea
                    value={formData.ssh_key}
                    onChange={(e) => setFormData({ ...formData, ssh_key: e.target.value })}
                    placeholder="粘贴 SSH 私钥内容（PEM 格式）&#10;-----BEGIN OPENSSH PRIVATE KEY-----&#10;...&#10;-----END OPENSSH PRIVATE KEY-----"
                    required={!editingServer}
                    rows={8}
                    className="w-full px-3 py-2 border border-gray-300 rounded-lg focus:ring-2 focus:ring-blue-500 focus:border-transparent font-mono text-sm"
                  />
                )}
              </div>

              <div className="bg-blue-50 border border-blue-200 rounded-lg p-4">
                <div className="flex items-start">
                  <span className="text-blue-600 mr-2">ℹ️</span>
                  <div className="text-sm text-blue-800">
                    <div className="font-medium mb-1">高性能部署说明：</div>
                    <ul className="list-disc list-inside space-y-1 text-xs">
                      <li>数据库连接池：最大 200 连接，空闲 100 连接</li>
                      <li>Redis 连接池：最大 500 活跃连接，空闲 100 连接</li>
                      <li>并发处理：1000 工作线程，10000 请求队列</li>
                      <li>缓存优化：启用内存缓存，TTL 300 秒</li>
                      <li>限流配置：10000 QPS，支持 20000 突发</li>
                      <li>压缩优化：Gzip 级别 6，启用响应压缩</li>
                    </ul>
                  </div>
                </div>
              </div>

              <div className="flex justify-end gap-3 pt-4">
                <button
                  type="button"
                  onClick={closeModal}
                  className="px-4 py-2 border border-gray-300 text-gray-700 rounded-lg hover:bg-gray-50 transition-colors"
                >
                  取消
                </button>
                <button
                  type="submit"
                  className="px-4 py-2 bg-blue-600 text-white rounded-lg hover:bg-blue-700 transition-colors"
                >
                  {editingServer ? '保存修改' : '添加服务器'}
                </button>
              </div>
            </form>
          </div>
        </div>
      )}
    </div>
  );
}
