import { NavLink, Route, Routes } from 'react-router-dom'
import Dashboard from './pages/Dashboard'
import Servers from './pages/Servers'
import AutoUpdate from './pages/AutoUpdate'

const NAV = [
  { to: '/', label: '集群总览', icon: '⊞', end: true },
  { to: '/servers', label: '服务器', icon: '▤' },
  { to: '/monitor', label: '监控可视化', icon: '▥' },
  { to: '/performance', label: '性能分析', icon: '◔' },
  { to: '/database', label: '数据库', icon: '▣' },
  { to: '/nodes', label: '主节点管理', icon: '♛' },
  { to: '/versions', label: '版本更新', icon: '◎' },
  { to: '/config', label: '配置管理', icon: '⚙' },
  { to: '/alerts', label: '告警通知', icon: '◔' },
  { to: '/audit', label: '审计日志', icon: '☰' },
  { to: '/system', label: '系统更新', icon: '⟳' },
]

function Placeholder({ title }: { title: string }) {
  return (
    <div className="p-8">
      <h1 className="text-2xl font-bold mb-2">{title}</h1>
      <p className="text-gray-500">此模块正在开发中。</p>
    </div>
  )
}

export default function App() {
  return (
    <div className="flex min-h-screen">
      <aside className="w-56 bg-white border-r border-gray-200 flex-shrink-0">
        <div className="h-14 flex items-center px-5 border-b border-gray-200">
          <span className="font-semibold text-gray-900">new-api 集群管理</span>
        </div>
        <nav className="py-3">
          {NAV.map((item) => (
            <NavLink
              key={item.to}
              to={item.to}
              end={item.end}
              className={({ isActive }) =>
                `flex items-center gap-3 px-5 py-2 text-sm transition-colors ${
                  isActive
                    ? 'bg-blue-50 text-blue-700 font-medium'
                    : 'text-gray-700 hover:bg-gray-50'
                }`
              }
            >
              <span className="w-4 text-center opacity-70">{item.icon}</span>
              {item.label}
            </NavLink>
          ))}
        </nav>
      </aside>

      <div className="flex-1 flex flex-col min-w-0">
        <header className="h-14 bg-white border-b border-gray-200 flex items-center justify-end px-6 gap-4">
          <span className="text-sm text-gray-500">admin</span>
        </header>
        <main className="flex-1 min-w-0 overflow-auto">
          <Routes>
            <Route path="/" element={<Dashboard />} />
            <Route path="/servers" element={<Servers />} />
            <Route path="/monitor" element={<Dashboard />} />
            <Route path="/performance" element={<Placeholder title="性能分析" />} />
            <Route path="/database" element={<Placeholder title="数据库" />} />
            <Route path="/nodes" element={<Placeholder title="主节点管理" />} />
            <Route path="/versions" element={<AutoUpdate />} />
            <Route path="/config" element={<Placeholder title="配置管理" />} />
            <Route path="/alerts" element={<Placeholder title="告警通知" />} />
            <Route path="/audit" element={<Placeholder title="审计日志" />} />
            <Route path="/system" element={<AutoUpdate />} />
          </Routes>
        </main>
      </div>
    </div>
  )
}
