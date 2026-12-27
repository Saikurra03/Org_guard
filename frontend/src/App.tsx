import React, { useState, useEffect, Component, ErrorInfo, ReactNode } from 'react';
import { BrowserRouter, Routes, Route, NavLink, useLocation } from 'react-router-dom';
import api, { API_BASE, bootstrapDashboardSession, Event as ApiEvent, ScannerStats, ConfigResponse, Receipt, Policy } from './api';
import './App.css';

// ---------------- Notification Types ----------------

interface Notification {
  id: string;
  type: string; // 'approval_created', 'approval_approved', 'approval_rejected', 'audit'
  approvalId?: string;
  employeeId?: string;
  employeeName?: string;
  departmentId?: string;
  resourceId?: string;
  operation?: string;
  reason?: string;
  status?: string;
  timestamp: string;
  read: boolean;
}

// ---------------- Toast Notification Component ----------------

function Toast({ notification, onDismiss, onApprove, onReject }: {
  notification: Notification;
  onDismiss: () => void;
  onApprove?: (id: string) => void;
  onReject?: (id: string) => void;
}) {

  return (
    <div className="toast" style={{
      position: 'fixed',
      top: '20px',
      right: '20px',
      zIndex: 9999,
      background: '#1B2A41',
      color: '#ffffff',
      border: '1px solid #334155',
      borderRadius: '8px',
      padding: '1rem',
      minWidth: '340px',
      boxShadow: '0 8px 24px rgba(0,0,0,0.25)',
      animation: 'slideIn 0.3s ease-out',
    }}>
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start', marginBottom: '0.5rem' }}>
        <div style={{ fontWeight: '700', fontSize: '0.9rem', display: 'flex', alignItems: 'center', gap: '6px' }}>
          <span style={{ background: '#3b82f6', color: '#fff', borderRadius: '4px', padding: '2px 8px', fontSize: '0.75rem' }}>
            APR
          </span>
          <span style={{ color: '#f8fafc' }}>{notification.approvalId || notification.id}</span>
        </div>
        <button onClick={onDismiss} style={{
          background: 'transparent',
          border: 'none',
          color: '#94a3b8',
          cursor: 'pointer',
          padding: '4px',
          fontSize: '1.2rem',
          lineHeight: '1',
        }}>✕</button>
      </div>

      <div style={{ marginBottom: '0.5rem', fontSize: '0.85rem', lineHeight: '1.4' }}>
        <div style={{ fontWeight: '600', color: '#f8fafc', marginBottom: '2px' }}>
          {notification.type === 'approval_created' ? '🔔 New Approval Request' :
           notification.type === 'approval_approved' ? '✅ Approval Approved' :
           notification.type === 'approval_rejected' ? '❌ Approval Rejected' : '📋 Notification'}
        </div>
        <div style={{ color: '#cbd5e1', fontSize: '0.8rem' }}>
          <strong>Employee:</strong> {notification.employeeId || '-'}<br />
          <strong>Department:</strong> {notification.departmentId || '-'}<br />
          <strong>Resource:</strong> {notification.resourceId || '-'}<br />
          <strong>Operation:</strong> {notification.operation || '-'}<br />
          <strong>Reason:</strong> {notification.reason || '-'}<br />
          <strong>Time:</strong> {new Date(notification.timestamp).toLocaleString()}
        </div>
      </div>

      {notification.status === 'pending' && onApprove && onReject && (
        <div style={{ display: 'flex', gap: '8px', marginTop: '0.75rem' }}>
          <button onClick={() => onApprove(notification.approvalId || notification.id)} style={{
            flex: 1,
            background: '#22c55e',
            color: '#fff',
            border: 'none',
            borderRadius: '6px',
            padding: '0.5rem 1rem',
            fontWeight: '600',
            fontSize: '0.85rem',
            cursor: 'pointer',
          }}>Approve</button>
          <button onClick={() => onReject(notification.approvalId || notification.id)} style={{
            flex: 1,
            background: '#ef4444',
            color: '#fff',
            border: 'none',
            borderRadius: '6px',
            padding: '0.5rem 1rem',
            fontWeight: '600',
            fontSize: '0.85rem',
            cursor: 'pointer',
          }}>Reject</button>
        </div>
      )}
    </div>
  );
}

// ---------------- Notification Bell (Header) ----------------

function NotificationBell({ unreadCount, onOpen }: { unreadCount: number; onOpen: () => void }) {
  return (
    <button onClick={onOpen} style={{
      background: 'transparent',
      border: '1px solid #334155',
      borderRadius: '6px',
      padding: '6px 10px',
      color: '#94a3b8',
      cursor: 'pointer',
      fontSize: '1.1rem',
      position: 'relative',
    }}>
      🔔
      {unreadCount > 0 && (
        <span style={{
          position: 'absolute',
          top: '-6px',
          right: '-6px',
          background: '#ef4444',
          color: '#fff',
          borderRadius: '50%',
          fontSize: '0.7rem',
          padding: '2px 6px',
          fontWeight: 'bold',
        }}>{unreadCount}</span>
      )}
    </button>
  );
}

// ---------------- Error Boundary ----------------

interface ErrorBoundaryState {
  hasError: boolean;
  errorMessage: string;
}

class ErrorBoundary extends Component<{ children: ReactNode }, ErrorBoundaryState> {
  constructor(props: { children: ReactNode }) {
    super(props);
    this.state = { hasError: false, errorMessage: '' };
  }

  static getDerivedStateFromError(error: Error): ErrorBoundaryState {
    return { hasError: true, errorMessage: error.message };
  }

  componentDidCatch(error: Error, errorInfo: ErrorInfo) {
    console.error('ErrorBoundary caught:', error, errorInfo);
  }

  render() {
    if (this.state.hasError) {
      return (
        <div className="login-page">
          <div className="login-card">
            <h1>Application Error</h1>
            <div className="error">{this.state.errorMessage}</div>
            <button onClick={() => window.location.reload()} className="btn btn-primary">
              Reload Page
            </button>
          </div>
        </div>
      );
    }
    return this.props.children;
  }
}

// Navigation menu items
const NAV_ITEMS = [
  { path: '/', label: 'Dashboard', icon: '📊' },
  { path: '/employees', label: 'Employees', icon: '👥' },
  { path: '/departments', label: 'Departments', icon: '🏢' },
  { path: '/roles', label: 'Roles', icon: '👔' },
  { path: '/resources', label: 'Resources', icon: '🔐' },
  { path: '/approvals', label: 'Approvals', icon: '✅' },
  { path: '/authorize', label: 'Authorization', icon: '🛡️' },
  { path: '/audit', label: 'Audit', icon: '📋' },
  { path: '/policies', label: 'Policies', icon: '📜' },
  { path: '/events', label: 'Events', icon: '⚠️' },
  { path: '/scanner-stats', label: 'Scanner Stats', icon: '📈' },
  { path: '/config', label: 'Config', icon: '⚙️' },
  { path: '/receipts', label: 'Receipts', icon: '🧾' },
  { path: '/health', label: 'Health', icon: '❤️' },
  { path: '/live-monitoring', label: 'Live Monitoring', icon: '🔴' },
];

// ---------------- Layout ----------------

function Layout({ children }: { children: React.ReactNode }) {
  const [sidebarOpen, setSidebarOpen] = useState(true);
  const location = useLocation();
  const [notifications, setNotifications] = useState<Notification[]>([]);
  const [notificationPanelOpen, setNotificationPanelOpen] = useState(false);
  const [sseConnected, setSseConnected] = useState(false);

  const unreadCount = notifications.filter(n => !n.read).length;

  // Connect to OrgGuard SSE stream for real-time approval notifications
  useEffect(() => {
    void bootstrapDashboardSession();
    const eventSource = new EventSource(`${API_BASE}/stream`, {
      withCredentials: true,
    });

    eventSource.onopen = () => {
      setSseConnected(true);
    };

    eventSource.onmessage = (event) => {
      try {
        const data = JSON.parse(event.data);
        if (data.type === 'connected' || data.type === 'heartbeat') return;

        const notification: Notification = {
          id: data.id,
          type: data.decision || data.type,
          approvalId: data.id,
          employeeId: data.employee_id,
          departmentId: data.department_id,
          resourceId: data.resource_id,
          operation: data.operation,
          reason: data.reason || data.details || '',
          status: data.decision,
          timestamp: data.timestamp || new Date().toISOString(),
          read: false,
        };

        setNotifications(prev => [notification, ...prev].slice(0, 50));
      } catch {
        // ignore parse errors
      }
    };

    eventSource.onerror = () => {
      setSseConnected(false);
      eventSource.close();
    };

    return () => {
      eventSource.close();
    };
  }, []);

  const markRead = (id: string) => {
    setNotifications(prev => prev.map(n => n.id === id ? { ...n, read: true } : n));
  };

  const dismissNotification = (id: string) => {
    setNotifications(prev => prev.filter(n => n.id !== id));
  };

  const handleApprove = async (approvalId: string) => {
    try {
      await api.approveApproval(approvalId, { approver_id: '' });
      setNotifications(prev => prev.map(n =>
        n.approvalId === approvalId || n.id === approvalId
          ? { ...n, status: 'approved', type: 'approval_approved', read: true }
          : n
      ));
    } catch (err: any) {
      console.error('Failed to approve:', err);
      window.alert(err.message || 'Failed to approve request.');
    }
  };

  const handleReject = async (approvalId: string) => {
    try {
      await api.rejectApproval(approvalId, { approver_id: '', reason: 'Rejected from dashboard notification' });
      setNotifications(prev => prev.map(n =>
        n.approvalId === approvalId || n.id === approvalId
          ? { ...n, status: 'rejected', type: 'approval_rejected', read: true }
          : n
      ));
    } catch (err: any) {
      console.error('Failed to reject:', err);
      window.alert(err.message || 'Failed to reject request.');
    }
  };

  return (
    <div className="app">
      {/* Mobile hamburger toggle */}
      <button
        className="mobile-toggle"
        onClick={() => setSidebarOpen(!sidebarOpen)}
        aria-label="Toggle sidebar"
      >
        ☰
      </button>

      {/* Sidebar */}
      <aside className={`sidebar ${sidebarOpen ? 'open' : 'closed'}`}>
        <div className="sidebar-brand">
          <span className="brand-icon">🛡️</span>
          <span className="brand-text">OrgGuard</span>
        </div>
        <nav className="sidebar-nav">
          {NAV_ITEMS.map((item) => {
            return (
              <NavLink
                key={item.path}
                to={item.path}
                className={({ isActive }) =>
                  `nav-link ${isActive ? 'active' : ''} ${isActive ? 'bg-navy-100 text-navy-900' : 'text-gray-600 hover:bg-gray-100'}`
                }
              >
                <span className="nav-icon">{item.icon}</span>
                <span className="nav-label">{item.label}</span>
              </NavLink>
            );
          })}
        </nav>
      </aside>

      {/* Main content area */}
      <main className={`main ${sidebarOpen ? '' : 'sidebar-closed'}`}>
        {/* Top header */}
        <header className="top-header">
          <div className="header-left">
            <h1 className="page-title">{getPageTitle(location.pathname)}</h1>
          </div>
          <div className="header-right">
            <div className="user-badge">
              <span className="user-icon">👤</span>
              <span className="user-text">Authenticated</span>
            </div>
            <NotificationBell unreadCount={unreadCount} onOpen={() => setNotificationPanelOpen(true)} />
            <div style={{
              fontSize: '0.75rem',
              color: sseConnected ? '#22c55e' : '#ef4444',
              marginLeft: '12px',
            }}>
              {sseConnected ? '🔴 Live: Connected' : '🔴 Live: Disconnected'}
            </div>
          </div>
        </header>

        <div className="page-content">{children}</div>

        {/* Toast notifications (top-right) */}
        <div className="toast-container">
          {notifications.slice(0, 5).map((n) => (
            <Toast
              key={n.id}
              notification={n}
              onDismiss={() => { markRead(n.id); dismissNotification(n.id); }}
              onApprove={handleApprove}
              onReject={handleReject}
            />
          ))}
        </div>

        {/* Notification panel (slide-in) */}
        {notificationPanelOpen && (
          <div className="notification-panel" onClick={(e) => e.stopPropagation()}>
            <div style={{
              display: 'flex', justifyContent: 'space-between', alignItems: 'center',
              padding: '1rem', background: '#1B2A41', borderBottom: '1px solid #334155',
            }}>
              <h2 style={{ margin: 0, color: '#f8fafc', fontSize: '1rem' }}>Notifications</h2>
              <button onClick={() => setNotificationPanelOpen(false)} style={{
                background: 'transparent', border: 'none', color: '#94a3b8', cursor: 'pointer',
              }}>✕</button>
            </div>
            <div style={{ padding: '1rem', maxHeight: '60vh', overflowY: 'auto' }}>
              {notifications.length === 0 && (
                <p style={{ color: '#94a3b8', fontSize: '0.85rem', textAlign: 'center', marginTop: '2rem' }}>
                  No notifications.
                </p>
              )}
              {notifications.map((n) => (
                <div key={n.id} onClick={() => markRead(n.id)} style={{
                  padding: '0.75rem',
                  borderBottom: '1px solid #334155',
                  background: n.read ? '#1B2A41' : '#1e293b',
                  cursor: 'pointer',
                }}>
                  <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: '0.85rem', marginBottom: '4px' }}>
                    <span style={{ fontWeight: '600', color: '#f8fafc' }}>
                      {n.approvalId || n.id}
                    </span>
                    <span style={{
                      color: n.status === 'approved' ? '#22c55e' : n.status === 'rejected' ? '#ef4444' : '#f59e0b',
                      fontSize: '0.75rem',
                      textTransform: 'uppercase',
                    }}>
                      {n.status || n.type}
                    </span>
                  </div>
                  <div style={{ fontSize: '0.8rem', color: '#cbd5e1', marginBottom: '4px' }}>
                    {n.employeeId} → {n.resourceId} ({n.operation})
                  </div>
                  <div style={{ fontSize: '0.75rem', color: '#94a3b8' }}>
                    {new Date(n.timestamp).toLocaleString()}
                  </div>
                  {!n.read && n.status === 'pending' && (
                    <div style={{ marginTop: '6px', display: 'flex', gap: '6px' }}>
                      <button onClick={(e) => { e.stopPropagation(); handleApprove(n.approvalId || n.id); }} style={{
                        background: '#22c55e', border: 'none', color: '#fff', borderRadius: '4px',
                        padding: '4px 10px', fontSize: '0.75rem', cursor: 'pointer',
                      }}>Approve</button>
                      <button onClick={(e) => { e.stopPropagation(); handleReject(n.approvalId || n.id); }} style={{
                        background: '#ef4444', border: 'none', color: '#fff', borderRadius: '4px',
                        padding: '4px 10px', fontSize: '0.75rem', cursor: 'pointer',
                      }}>Reject</button>
                    </div>
                  )}
                </div>
              ))}
            </div>
          </div>
        )}
      </main>
    </div>
  );
}

function getPageTitle(path: string): string {
  const item = NAV_ITEMS.find((i) => i.path === path || (i.path === '/' && path === '/'));
  return item ? item.label : 'OrgGuard';
}

// ---------------- Dashboard ----------------

function Dashboard() {
  const [stats, setStats] = useState<any>({
    employees: 0,
    departments: 0,
    roles: 0,
    resources: [],
    recentAudit: [],
  });
  const [loading, setLoading] = useState(true);

  const [error, setError] = useState<string>('');

  useEffect(() => {
    Promise.allSettled([
      api.listEmployees(),
      api.listDepartments(),
      api.listRoles(),
      api.listResources(),
      api.listAudit({ limit: 5 }),
    ]).then((results) => {
      // Check if any promise rejected
      const hasRejection = results.some(
        (r) => r.status === 'rejected'
      );
      if (hasRejection) {
        setError('Failed to load dashboard data. The API may not be running or you may not be logged in.');
        setLoading(false);
        return;
      }
      // All promises resolved successfully
      const statsData = results.map((r) => r.value);
      setStats({
        employees: results[0]?.value?.employees?.length ?? 0,
        departments: results[1]?.value?.departments?.length ?? 0,
        roles: results[2]?.value?.roles?.length ?? 0,
        resources: results[3]?.value?.resources ?? [],
        recentAudit: results[4]?.value?.entries ?? [],
      });
      setLoading(false);
    }).catch((err) => {
      setError('Error loading dashboard data: ' + err.message);
      setLoading(false);
    });
  }, []);

  if (loading) return <div className="loading">Loading...</div>;

  if (error) return <div className="page"><div className="error">{error}</div></div>;

  const restrictedRes = (stats.resources || []).filter((r: any) => r.sensitivity === 'RESTRICTED').length;

  return (
    <div className="page">
      <div className="page-header">
        <h1>Dashboard</h1>
        <p className="page-subtitle">Overview of your OrgGuard security posture</p>
      </div>
      <div className="stats-grid">
        <div className="stat-card stat-blue">
          <div className="stat-value">{stats.employees}</div>
          <div className="stat-label">Employees</div>
        </div>
        <div className="stat-card stat-green">
          <div className="stat-value">{stats.departments}</div>
          <div className="stat-label">Departments</div>
        </div>
        <div className="stat-card stat-purple">
          <div className="stat-value">{stats.roles}</div>
          <div className="stat-label">Roles</div>
        </div>
        <div className="stat-card stat-orange">
          <div className="stat-value">{ (stats.resources || []).length }</div>
          <div className="stat-label">Resources</div>
        </div>
        <div className="stat-card stat-red">
          <div className="stat-value">{restrictedRes}</div>
          <div className="stat-label">Restricted Resources</div>
        </div>
      </div>
      <div className="recent-audit">
        <div className="card-header">
          <h2>Recent Audit Events</h2>
        </div>
        <table className="data-table">
          <thead>
            <tr>
              <th>Time</th>
              <th>Employee</th>
              <th>Resource</th>
              <th>Operation</th>
              <th>Decision</th>
            </tr>
          </thead>
          <tbody>
            {stats.recentAudit.map((e: any) => (
              <tr key={e.id}>
                <td>{new Date(e.timestamp).toLocaleString()}</td>
                <td>{e.employee_name || e.employee_id}</td>
                <td>{e.resource_name || e.resource_id}</td>
                <td>{e.operation}</td>
                <td>
                  <span className={`verdict-badge verdict-${e.decision}`}>{e.decision}</span>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  );
}

// ---------------- Employees ----------------

function EmployeesPage() {
  const [emps, setEmps] = useState<any[]>([]);
  const [loading, setLoading] = useState(true);
  const [showForm, setShowForm] = useState(false);
  const [form, setForm] = useState({ id: '', name: '', email: '', department_id: '', status: 'active' as const });

  useEffect(() => {
    api.listEmployees().then(({ employees }: any) => { setEmps(employees || []); setLoading(false); });
  }, []);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    await api.createEmployee(form);
    setShowForm(false);
    setForm({ id: '', name: '', email: '', department_id: '', status: 'active' });
    const { employees } = await api.listEmployees();
    setEmps(employees);
  };

  if (loading) return <div className="loading">Loading...</div>;

  return (
    <div className="page">
      <div className="page-header">
        <div className="page-title-wrapper">
          <h1>Employees</h1>
        </div>
        <button onClick={() => setShowForm(!showForm)} className="btn btn-primary">{showForm ? 'Cancel' : 'Add Employee'}</button>
      </div>
      {showForm && (
        <form onSubmit={handleSubmit} className="create-form">
          <input placeholder="Employee ID" value={form.id} onChange={(e) => setForm({ ...form, id: e.target.value })} required />
          <input placeholder="Name" value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} required />
          <input placeholder="Email" value={form.email} onChange={(e) => setForm({ ...form, email: e.target.value })} />
          <input placeholder="Department ID" value={form.department_id} onChange={(e) => setForm({ ...form, department_id: e.target.value })} />
          <select value={form.status} onChange={(e) => setForm({ ...form, status: e.target.value as any })}>
            <option value="active">Active</option>
            <option value="suspended">Suspended</option>
          </select>
          <button type="submit" className="btn btn-primary">Create</button>
        </form>
      )}
      <table className="data-table">
        <thead>
          <tr><th>ID</th><th>Name</th><th>Email</th><th>Department</th><th>Status</th><th>Actions</th></tr>
        </thead>
        <tbody>
          {emps.map((e) => (
            <tr key={e.id}>
              <td>{e.id}</td>
              <td>{e.name}</td>
              <td>{e.email || '-'}</td>
              <td>{e.department_id || '-'}</td>
              <td><span className={`status-badge status-${e.status}`}>{e.status}</span></td>
              <td>
                <button className="btn btn-sm btn-primary" onClick={async () => {
                  await api.updateEmployee(e.id, { status: e.status === 'active' ? 'suspended' : 'active' });
                  const { employees } = await api.listEmployees();
                  setEmps(employees);
                }}>
                  {e.status === 'active' ? 'Suspend' : 'Activate'}
                </button>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

// ---------------- Departments ----------------

function DepartmentsPage() {
  const [depts, setDepts] = useState<any[]>([]);
  const [loading, setLoading] = useState(true);
  const [showForm, setShowForm] = useState(false);
  const [form, setForm] = useState({ id: '', name: '', description: '', parent_id: '' });

  useEffect(() => {
    api.listDepartments().then(({ departments }: any) => { setDepts(departments || []); setLoading(false); });
  }, []);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    await api.createDepartment(form);
    setShowForm(false);
    setForm({ id: '', name: '', description: '', parent_id: '' });
    const { departments } = await api.listDepartments();
    setDepts(departments);
  };

  if (loading) return <div className="loading">Loading...</div>;

  return (
    <div className="page">
      <div className="page-header">
        <div className="page-title-wrapper">
          <h1>Departments</h1>
        </div>
        <button onClick={() => setShowForm(!showForm)} className="btn btn-primary">{showForm ? 'Cancel' : 'Add Department'}</button>
      </div>
      {showForm && (
        <form onSubmit={handleSubmit} className="create-form">
          <input placeholder="Department ID" value={form.id} onChange={(e) => setForm({ ...form, id: e.target.value })} required />
          <input placeholder="Name" value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} required />
          <input placeholder="Description" value={form.description} onChange={(e) => setForm({ ...form, description: e.target.value })} />
          <input placeholder="Parent Department ID (optional)" value={form.parent_id} onChange={(e) => setForm({ ...form, parent_id: e.target.value })} />
          <button type="submit" className="btn btn-primary">Create</button>
        </form>
      )}
      <table className="data-table">
        <thead>
          <tr><th>ID</th><th>Name</th><th>Description</th><th>Parent</th></tr>
        </thead>
        <tbody>
          {depts.map((d) => (
            <tr key={d.id}>
              <td>{d.id}</td>
              <td>{d.name}</td>
              <td>{d.description || '-'}</td>
              <td>{d.parent_id || '-'}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

// ---------------- Roles ----------------

function RolesPage() {
  const [roles, setRoles] = useState<any[]>([]);
  const [loading, setLoading] = useState(true);
  const [showForm, setShowForm] = useState(false);
  const [form, setForm] = useState({ id: '', name: '', description: '', department_id: '', permissions: '' });

  useEffect(() => {
    api.listRoles().then(({ roles }: any) => { setRoles(roles || []); setLoading(false); });
  }, []);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    const perms = form.permissions.split(',').map((p: string) => p.trim()).filter(Boolean);
    await api.createRole({ ...form, permissions: perms });
    setShowForm(false);
    setForm({ id: '', name: '', description: '', department_id: '', permissions: '' });
    const { roles: newRoles } = await api.listRoles();
    setRoles(newRoles);
  };

  const handleAssign = async (roleId: string) => {
    const empId = window.prompt('Employee ID to assign:');
    if (!empId) return;
    await api.assignRole(roleId, { employee_id: empId });
    const { roles: newRoles } = await api.listRoles();
    setRoles(newRoles);
  };

  if (loading) return <div className="loading">Loading...</div>;

  return (
    <div className="page">
      <div className="page-header">
        <div className="page-title-wrapper">
          <h1>Roles</h1>
        </div>
        <button onClick={() => setShowForm(!showForm)} className="btn btn-primary">{showForm ? 'Cancel' : 'Add Role'}</button>
      </div>
      {showForm && (
        <form onSubmit={handleSubmit} className="create-form">
          <input placeholder="Role ID" value={form.id} onChange={(e) => setForm({ ...form, id: e.target.value })} required />
          <input placeholder="Name" value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} required />
          <input placeholder="Description" value={form.description} onChange={(e) => setForm({ ...form, description: e.target.value })} />
          <input placeholder="Department ID (optional)" value={form.department_id} onChange={(e) => setForm({ ...form, department_id: e.target.value })} />
          <input placeholder="Permissions (comma-separated)" value={form.permissions} onChange={(e) => setForm({ ...form, permissions: e.target.value })} />
          <button type="submit" className="btn btn-primary">Create</button>
        </form>
      )}
      <table className="data-table">
        <thead>
          <tr><th>ID</th><th>Name</th><th>Description</th><th>Department</th><th>Permissions</th><th>Actions</th></tr>
        </thead>
        <tbody>
          {roles.map((r: any) => (
            <tr key={r.id}>
              <td>{r.id}</td>
              <td>{r.name}</td>
              <td>{r.description || '-'}</td>
              <td>{r.department_id || '-'}</td>
              <td>{r.permissions?.join(', ') || '-'}</td>
              <td>
                <button className="btn btn-sm btn-primary" onClick={() => handleAssign(r.id)}>Assign</button>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

// ---------------- Resources ----------------

function ResourcesPage() {
  const [resources, setResources] = useState<any[]>([]);
  const [loading, setLoading] = useState(true);
  const [showForm, setShowForm] = useState(false);
  const [form, setForm] = useState({ id: '', name: '', description: '', type: '', owner_department_id: '', sensitivity: 'PUBLIC' as const });

  useEffect(() => {
    api.listResources().then(({ resources }: any) => { setResources(resources || []); setLoading(false); });
  }, []);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    await api.createResource(form);
    setShowForm(false);
    setForm({ id: '', name: '', description: '', type: '', owner_department_id: '', sensitivity: 'PUBLIC' });
    const { resources: newResources } = await api.listResources();
    setResources(newResources);
  };

  if (loading) return <div className="loading">Loading...</div>;

  return (
    <div className="page">
      <div className="page-header">
        <div className="page-title-wrapper">
          <h1>Resources</h1>
        </div>
        <button onClick={() => setShowForm(!showForm)} className="btn btn-primary">{showForm ? 'Cancel' : 'Add Resource'}</button>
      </div>
      {showForm && (
        <form onSubmit={handleSubmit} className="create-form">
          <input placeholder="Resource ID" value={form.id} onChange={(e) => setForm({ ...form, id: e.target.value })} required />
          <input placeholder="Name" value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} required />
          <input placeholder="Description" value={form.description} onChange={(e) => setForm({ ...form, description: e.target.value })} />
          <input placeholder="Type (e.g. database, api_endpoint)" value={form.type} onChange={(e) => setForm({ ...form, type: e.target.value })} required />
          <input placeholder="Owner Department ID" value={form.owner_department_id} onChange={(e) => setForm({ ...form, owner_department_id: e.target.value })} required />
          <select value={form.sensitivity} onChange={(e) => setForm({ ...form, sensitivity: e.target.value as any })}>
            <option value="PUBLIC">Public</option>
            <option value="INTERNAL">Internal</option>
            <option value="CONFIDENTIAL">Confidential</option>
            <option value="RESTRICTED">Restricted</option>
          </select>
          <button type="submit" className="btn btn-primary">Create</button>
        </form>
      )}
      <table className="data-table">
        <thead>
          <tr><th>ID</th><th>Name</th><th>Type</th><th>Owner Dept</th><th>Sensitivity</th></tr>
        </thead>
        <tbody>
          {resources.map((r: any) => (
            <tr key={r.id}>
              <td>{r.id}</td>
              <td>{r.name}</td>
              <td>{r.type}</td>
              <td>{r.owner_department_id}</td>
              <td><span className={`sens-badge sens-${r.sensitivity}`}>{r.sensitivity}</span></td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

// ---------------- Approvals ----------------

function ApprovalsPage() {
  const [approvals, setApprovals] = useState<any[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const [creating, setCreating] = useState(false);
  const [createForm, setCreateForm] = useState({
    employee_id: '',
    resource_id: '',
    operation: 'WRITE',
    department_id: '',
    reason: '',
    requested_by: '',
    expires_at: '',
    effective_from: '',
  });
  const [approvingId, setApprovingId] = useState<string | null>(null);
  const [rejectingId, setRejectingId] = useState<string | null>(null);
  const [revokingId, setRevokingId] = useState<string | null>(null);

  useEffect(() => {
    loadApprovals();
  }, []);

  const loadApprovals = async () => {
    setError('');
    try {
      const { approvals: data } = await api.listApprovals();
      setApprovals(data || []);
    } catch (err: any) {
      setError('Failed to load approvals: ' + (err.message || 'unknown error'));
    } finally {
      setLoading(false);
    }
  };

  const handleCreate = async (e: React.FormEvent) => {
    e.preventDefault();
    setError('');
    setCreating(true);
    try {
      await api.createApproval(createForm);
      setCreateForm({
        employee_id: '',
        resource_id: '',
        operation: 'WRITE',
        department_id: '',
        reason: '',
        requested_by: '',
        expires_at: '',
        effective_from: '',
      });
      await loadApprovals();
    } catch (err: any) {
      setError('Failed to create approval: ' + (err.message || 'unknown error'));
    } finally {
      setCreating(false);
    }
  };

  const handleApprove = async (id: string) => {
    setError('');
    setApprovingId(id);
    try {
      await api.approveApproval(id, { approver_id: '' });
      await loadApprovals();
    } catch (err: any) {
      setError('Failed to approve: ' + (err.message || 'unknown error'));
    } finally {
      setApprovingId(null);
    }
  };

  const handleReject = async (id: string) => {
    const reason = window.prompt('Reject reason:', 'Not authorized');
    if (reason === null) return;
    setError('');
    setRejectingId(id);
    try {
      await api.rejectApproval(id, { approver_id: '', reason });
      await loadApprovals();
    } catch (err: any) {
      setError('Failed to reject: ' + (err.message || 'unknown error'));
    } finally {
      setRejectingId(null);
    }
  };

  const handleRevoke = async (id: string) => {
    if (!window.confirm('Revoke this approval?')) return;
    setError('');
    setRevokingId(id);
    try {
      await api.revokeApproval(id, { revoked_by: '' });
      await loadApprovals();
    } catch (err: any) {
      setError('Failed to revoke: ' + (err.message || 'unknown error'));
    } finally {
      setRevokingId(null);
    }
  };

  const formatDateTime = (val: string | null | undefined): string => {
    if (!val) return '-';
    try {
      const d = new Date(val);
      if (isNaN(d.getTime())) return '-';
      const pad = (n: number) => String(n).padStart(2, '0');
      return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
    } catch {
      return '-';
    }
  };

  if (loading) return <div className="loading">Loading...</div>;

  return (
    <div className="page">
      <h1>Approvals</h1>

      <p className="hint">Review and manage authorization requests. Decisions are recorded against the authenticated dashboard operator.</p>

      {error && <div className="error">{error}</div>}

      <form onSubmit={handleCreate} className="create-form">
        <h3>Create Approval Request</h3>
        <div className="form-grid">
          <input placeholder="Employee ID" value={createForm.employee_id} onChange={(e) => setCreateForm({ ...createForm, employee_id: e.target.value })} required />
          <input placeholder="Resource ID" value={createForm.resource_id} onChange={(e) => setCreateForm({ ...createForm, resource_id: e.target.value })} required />
          <select value={createForm.operation} onChange={(e) => setCreateForm({ ...createForm, operation: e.target.value as any })}>
            <option value="READ">Read</option>
            <option value="WRITE">Write</option>
            <option value="EXPORT">Export</option>
            <option value="DELETE">Delete</option>
          </select>
          <input placeholder="Department ID" value={createForm.department_id} onChange={(e) => setCreateForm({ ...createForm, department_id: e.target.value })} />
          <input placeholder="Reason" value={createForm.reason} onChange={(e) => setCreateForm({ ...createForm, reason: e.target.value })} required />
          <input placeholder="Requested By" value={createForm.requested_by} onChange={(e) => setCreateForm({ ...createForm, requested_by: e.target.value })} required />
          <input type="datetime-local" value={createForm.expires_at} onChange={(e) => setCreateForm({ ...createForm, expires_at: e.target.value })} />
          <input type="datetime-local" value={createForm.effective_from} onChange={(e) => setCreateForm({ ...createForm, effective_from: e.target.value })} />
          <button type="submit" className="btn btn-primary" disabled={creating}>{creating ? 'Creating...' : 'Create'}</button>
        </div>
      </form>

      <table className="data-table">
        <thead>
          <tr>
            <th>ID</th>
            <th>Employee</th>
            <th>Resource</th>
            <th>Operation</th>
            <th>Department</th>
            <th>Status</th>
            <th>Requested By</th>
            <th>Expires</th>
            <th>Actions</th>
          </tr>
        </thead>
        <tbody>
          {approvals.map((a: any) => (
            <tr key={a.id}>
              <td>{a.id}</td>
              <td>{a.employee_id}</td>
              <td>{a.resource_id}</td>
              <td>{a.operation}</td>
              <td>{a.department_id || '-'}</td>
              <td>{a.status}</td>
              <td>{a.requested_by}</td>
              <td>{formatDateTime(a.expires_at)}</td>
              <td>
                {a.status === 'pending' ? (
                  <>
                    <button className="btn btn-sm btn-primary" onClick={() => handleApprove(a.id)} disabled={approvingId === a.id}>{approvingId === a.id ? 'Approving...' : 'Approve'}</button>
                    <button className="btn btn-sm btn-secondary" onClick={() => handleReject(a.id)} disabled={rejectingId === a.id}>{rejectingId === a.id ? 'Rejecting...' : 'Reject'}</button>
                  </>
                ) : (
                  <button className="btn btn-sm btn-danger" onClick={() => handleRevoke(a.id)} disabled={revokingId === a.id}>{revokingId === a.id ? 'Revoking...' : 'Revoke'}</button>
                )}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      {approvals.length === 0 && <p className="hint">No approval requests found.</p>}
    </div>
  );
}

// ---------------- Authorization ----------------

function AuthorizePage() {
  const [form, setForm] = useState({ employee_id: '', resource_id: '', operation: 'READ' as const, department_id: '' });
  const [decision, setDecision] = useState<any>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setLoading(true);
    setError('');
    try {
      const { decision: d } = await api.authorize(form);
      setDecision(d);
    } catch (err: any) {
      setError(err.message || 'Authorization check failed');
    } finally {
      setLoading(false);
    }
  };

  return (
    <div className="page">
      <h1>Authorization Check</h1>
      <form onSubmit={handleSubmit} className="authz-form">
        <input placeholder="Employee ID" value={form.employee_id} onChange={(e) => setForm({ ...form, employee_id: e.target.value })} required />
        <input placeholder="Resource ID" value={form.resource_id} onChange={(e) => setForm({ ...form, resource_id: e.target.value })} required />
        <select value={form.operation} onChange={(e) => setForm({ ...form, operation: e.target.value as any })}>
          <option value="READ">Read</option>
          <option value="WRITE">Write</option>
          <option value="EXPORT">Export</option>
          <option value="DELETE">Delete</option>
        </select>
        <input placeholder="Department ID (optional)" value={form.department_id} onChange={(e) => setForm({ ...form, department_id: e.target.value })} />
        <button type="submit" className="btn btn-primary" disabled={loading}>{loading ? 'Checking...' : 'Check Authorization'}</button>
      </form>
      {error && <div className="error">{error}</div>}
      {decision && (
        <div className="decision-card">
          <h2>Decision: <span className={`verdict-badge verdict-${decision.verdict}`}>{decision.verdict}</span></h2>
          <p><strong>Reason:</strong> {decision.reason}</p>
          <p><strong>Employee:</strong> {decision.employee_id}</p>
          <p><strong>Resource:</strong> {decision.resource_id}</p>
          <p><strong>Operation:</strong> {decision.operation}</p>
          {decision.department_id && <p><strong>Department:</strong> {decision.department_id}</p>}
        </div>
      )}
    </div>
  );
}

// ---------------- Audit ----------------

function AuditPage() {
  const [entries, setEntries] = useState<any[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const [filter, setFilter] = useState({ employee_id: '', decision: '' });

  useEffect(() => {
    loadAudit();

    const eventSource = new EventSource(`${API_BASE}/stream`, {
      withCredentials: true,
    });

    eventSource.onopen = () => {
      setError('');
    };

    eventSource.onmessage = (event) => {
      try {
        const data = JSON.parse(event.data);
        if (data.type === 'connected' || data.type === 'heartbeat') return;
        setEntries((prev) => {
          if (prev.some((e) => e.id === data.id)) return prev;
          return [data, ...prev].slice(0, 100);
        });
      } catch {
        // ignore parse errors
      }
    };

    eventSource.onerror = () => {
      eventSource.close();
    };

    return () => {
      eventSource.close();
    };
  }, []);

  const loadAudit = async () => {
    setError('');
    try {
      const { entries: data } = await api.listAudit({
        ...filter,
        limit: 50,
      });
      const sorted = (data || []).sort(
        (a, b) =>
          new Date(b.timestamp).getTime() - new Date(a.timestamp).getTime()
      );
      setEntries(sorted);
      setLoading(false);
    } catch (err: any) {
      setError('Failed to load audit: ' + (err.message || 'unknown error'));
      setLoading(false);
    }
  };

  if (loading) return <div className="loading">Loading...</div>;

  return (
    <div className="page">
      <h1>Audit Log</h1>
      {error && <div className="error">{error}</div>}
      <div className="page-header">
        <input
          placeholder="Filter by employee ID"
          value={filter.employee_id}
          onChange={(e) => setFilter({ ...filter, employee_id: e.target.value })}
        />
        <select
          value={filter.decision}
          onChange={(e) => setFilter({ ...filter, decision: e.target.value })}
        >
          <option value="">All Decisions</option>
          <option value="ALLOW">ALLOW</option>
          <option value="DENY">DENY</option>
          <option value="REDACT">REDACT</option>
          <option value="REQUIRE_APPROVAL">REQUIRE_APPROVAL</option>
        </select>
        <button onClick={loadAudit} className="btn btn-primary">
          Refresh
        </button>
      </div>
      <table className="data-table">
        <thead>
          <tr>
            <th>Time</th>
            <th>Employee</th>
            <th>Resource</th>
            <th>Operation</th>
            <th>Decision</th>
            <th>Reason</th>
            <th>Source</th>
          </tr>
        </thead>
        <tbody>
          {entries.map((e) => (
            <tr key={e.id}>
              <td>{new Date(e.timestamp).toLocaleString()}</td>
              <td>{e.employee_name || e.employee_id}</td>
              <td>{e.resource_name || e.resource_id}</td>
              <td>{e.operation}</td>
              <td>
                <span className={`verdict-badge verdict-${e.decision}`}>
                  {e.decision}
                </span>
              </td>
              <td>{e.reason}</td>
              <td>{e.source}</td>
            </tr>
          ))}
        </tbody>
      </table>
      {entries.length === 0 && <p className="hint">No audit records found.</p>}
    </div>
  );
}

// ---------------- Policy Management ----------------

function PolicyPage() {
  const [policies, setPolicies] = useState<Policy[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const [showForm, setShowForm] = useState(false);
  const [editingId, setEditingId] = useState<string | null>(null);
  const [form, setForm] = useState({
    name: '',
    description: '',
    rule: '',
    effect: 'REQUIRE_APPROVAL',
    scope: '',
    enabled: true,
    priority: 10,
  });
  const [deletingId, setDeletingId] = useState<string | null>(null);

  useEffect(() => {
    loadPolicies();
  }, []);

  const loadPolicies = async () => {
    setError('');
    try {
      const { policies: data } = await api.listPolicies();
      setPolicies(data || []);
    } catch (err: any) {
      setError('Failed to load policies: ' + (err.message || 'unknown error'));
    } finally {
      setLoading(false);
    }
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setError('');
    try {
      const scope = form.scope ? form.scope.split(',').map(s => s.trim()).filter(Boolean) : [];
      const body = {
        name: form.name,
        description: form.description,
        rule: form.rule,
        effect: form.effect,
        scope,
        enabled: form.enabled,
        priority: form.priority,
      };
      if (editingId) {
        await api.updatePolicy(editingId, body);
        setEditingId(null);
      } else {
        await api.createPolicy(body);
      }
      setForm({
        name: '', description: '', rule: '', effect: 'REQUIRE_APPROVAL',
        scope: '', enabled: true, priority: 10,
      });
      setShowForm(false);
      await loadPolicies();
    } catch (err: any) {
      setError('Failed to save policy: ' + (err.message || 'unknown error'));
    }
  };

  const handleEdit = (policy: Policy) => {
    setForm({
      name: policy.name,
      description: policy.description || '',
      rule: policy.rule,
      effect: policy.effect,
      scope: (policy.scope || []).join(', '),
      enabled: policy.enabled,
      priority: policy.priority,
    });
    setEditingId(policy.id);
    setShowForm(true);
  };

  const handleDelete = async (id: string) => {
    if (!window.confirm('Delete this policy?')) return;
    setDeletingId(id);
    try {
      await api.deletePolicy(id);
      await loadPolicies();
    } catch (err: any) {
      setError('Failed to delete policy: ' + (err.message || 'unknown error'));
    } finally {
      setDeletingId(null);
    }
  };

  const handleToggle = async (policy: Policy) => {
    try {
      await api.updatePolicy(policy.id, { enabled: !policy.enabled });
      await loadPolicies();
    } catch (err: any) {
      setError('Failed to toggle policy: ' + (err.message || 'unknown error'));
    }
  };

  if (loading) return <div className="loading">Loading...</div>;

  return (
    <div className="page">
      <h1>Policy Management</h1>

      {error && <div className="error">{error}</div>}

      <div className="page-header">
        <button
          onClick={() => { setForm({ name: '', description: '', rule: '', effect: 'REQUIRE_APPROVAL', scope: '', enabled: true, priority: 10 }); setEditingId(null); setShowForm(true); }}
          className="btn btn-primary"
        >
          {showForm ? 'Cancel' : 'Add Policy'}
        </button>
      </div>

      {showForm && (
        <form onSubmit={handleSubmit} className="create-form">
          <h3>{editingId ? 'Edit Policy' : 'Create Policy'}</h3>
          <input placeholder="Policy Name" value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} required />
          <input placeholder="Description" value={form.description} onChange={(e) => setForm({ ...form, description: e.target.value })} />
          <input placeholder="Rule (e.g. resource.sensitivity == 'RESTRICTED' && operation == 'WRITE' => REQUIRE_APPROVAL)" value={form.rule} onChange={(e) => setForm({ ...form, rule: e.target.value })} required />
          <select value={form.effect} onChange={(e) => setForm({ ...form, effect: e.target.value as any })}>
            <option value="ALLOW">ALLOW</option>
            <option value="DENY">DENY</option>
            <option value="REDACT">REDACT</option>
            <option value="REQUIRE_APPROVAL">REQUIRE_APPROVAL</option>
          </select>
          <input placeholder="Scope (comma-separated departments)" value={form.scope} onChange={(e) => setForm({ ...form, scope: e.target.value })} />
          <label style={{ display: 'flex', alignItems: 'center', gap: '0.5rem', marginTop: '0.5rem' }}>
            <input type="checkbox" checked={form.enabled} onChange={(e) => setForm({ ...form, enabled: e.target.checked })} />
            <span>Enabled</span>
          </label>
          <input placeholder="Priority" type="number" value={form.priority} onChange={(e) => setForm({ ...form, priority: parseInt(e.target.value) || 0 })} />
          <button type="submit" className="btn btn-primary">{editingId ? 'Update' : 'Create'}</button>
          <button type="button" onClick={() => setShowForm(false)} className="btn btn-secondary">Cancel</button>
        </form>
      )}

      <div className="filter-row">
        <input placeholder="Filter by effect (ALLOW/DENY/REDACT/REQUIRE_APPROVAL)" value="" onChange={(e) => { const v = e.target.value; api.listPolicies({ effect: v || undefined }).then(r => setPolicies(r.policies || [])); }} />
        <input placeholder="Filter by scope (department)" value="" onChange={(e) => { const v = e.target.value; api.listPolicies({ scope: v || undefined }).then(r => setPolicies(r.policies || [])); }} />
      </div>

      <table className="data-table">
        <thead>
          <tr>
            <th>Name</th>
            <th>Description</th>
            <th>Rule</th>
            <th>Effect</th>
            <th>Scope</th>
            <th>Priority</th>
            <th>Status</th>
            <th>Actions</th>
          </tr>
        </thead>
        <tbody>
          {policies.map((p) => (
            <tr key={p.id}>
              <td>{p.name}</td>
              <td>{p.description || '-'}</td>
              <td>{p.rule}</td>
              <td><span className={`verdict-badge verdict-${p.effect}`}>{p.effect}</span></td>
              <td>{p.scope?.join(', ') || '-'}</td>
              <td>{p.priority}</td>
              <td><span className={`status-badge status-${p.enabled ? 'active' : 'suspended'}`}>{p.enabled ? 'Enabled' : 'Disabled'}</span></td>
              <td>
                <button className="btn btn-sm btn-primary" onClick={() => handleEdit(p)}>Edit</button>
                <button className="btn btn-sm btn-primary" onClick={() => handleToggle(p)}>{p.enabled ? 'Disable' : 'Enable'}</button>
                <button className="btn btn-sm btn-danger" onClick={() => handleDelete(p.id)} disabled={deletingId === p.id}>{deletingId === p.id ? 'Deleting...' : 'Delete'}</button>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      {policies.length === 0 && <p className="hint">No policies found.</p>}
    </div>
  );
}

// ---------------- Security Events ----------------

function EventsPage() {
  const [events, setEvents] = useState<ApiEvent[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const [filter, setFilter] = useState({ type: '', severity: '', employee: '' });

  useEffect(() => {
    loadEvents();
  }, []);

  const loadEvents = async () => {
    setError('');
    try {
      const { events: data } = await api.listEvents({
        type: filter.type || undefined,
        severity: filter.severity || undefined,
        employee: filter.employee || undefined,
        limit: 100,
      });
      setEvents(data || []);
    } catch (err: any) {
      setError('Failed to load events: ' + (err.message || 'unknown error'));
    } finally {
      setLoading(false);
    }
  };

  if (loading) return <div className="loading">Loading...</div>;

  const severityColor: Record<string, string> = {
    critical: '#dc2626',
    high: '#ef4444',
    medium: '#f59e0b',
    low: '#8b5cf6',
    info: '#22c55e',
  };

  return (
    <div className="page">
      <h1>Security Events</h1>

      {error && <div className="error">{error}</div>}

      <div className="filter-row">
        <input placeholder="Filter by type (ALLOW/DENY/REDACT/REQUIRE_APPROVAL)" value={filter.type} onChange={(e) => setFilter({ ...filter, type: e.target.value })} />
        <select value={filter.severity} onChange={(e) => setFilter({ ...filter, severity: e.target.value })}>
          <option value="">All Severities</option>
          <option value="critical">Critical</option>
          <option value="high">High</option>
          <option value="medium">Medium</option>
          <option value="low">Low</option>
          <option value="info">Info</option>
        </select>
        <input placeholder="Filter by employee ID" value={filter.employee} onChange={(e) => setFilter({ ...filter, employee: e.target.value })} />
      </div>

      <table className="data-table">
        <thead>
          <tr>
            <th>Time</th>
            <th>Type</th>
            <th>Severity</th>
            <th>Employee</th>
            <th>Resource</th>
            <th>Operation</th>
            <th>Description</th>
            <th>Source</th>
          </tr>
        </thead>
        <tbody>
          {events.map((e) => (
            <tr key={e.id}>
              <td>{new Date(e.timestamp).toLocaleString()}</td>
              <td>{e.type}</td>
              <td><span className={`verdict-badge verdict-${e.severity}`} style={{ backgroundColor: severityColor[e.severity] || '#64748b' }}>{e.severity}</span></td>
              <td>{e.employee_id || '-'}</td>
              <td>{e.resource_id || '-'}</td>
              <td>{e.operation || '-'}</td>
              <td>{e.description}</td>
              <td>{e.source}</td>
            </tr>
          ))}
        </tbody>
      </table>
      {events.length === 0 && <p className="hint">No security events found.</p>}
    </div>
  );
}

// ---------------- Scanner Statistics ----------------

function ScannerStatsPage() {
  const [stats, setStats] = useState<ScannerStats | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');

  useEffect(() => {
    api.scannerStats().then(s => { setStats(s); setLoading(false); }).catch(err => { setError(err.message || 'Failed to load stats'); setLoading(false); });
  }, []);

  if (loading) return <div className="loading">Loading...</div>;

  if (error) return <div className="page"><div className="error">{error}</div></div>;

  return (
    <div className="page">
      <h1>Scanner Statistics</h1>

      <div className="stats-grid">
        <div className="stat-card stat-blue">
          <div className="stat-value">{stats?.scans_per_second.toFixed(1)}</div>
          <div className="stat-label">Scans / Second</div>
        </div>
        <div className="stat-card stat-green">
          <div className="stat-value">{stats?.total_scans}</div>
          <div className="stat-label">Total Scans</div>
        </div>
        <div className="stat-card stat-purple">
          <div className="stat-value">{stats?.avg_latency_ms.toFixed(1)}</div>
          <div className="stat-label">Avg Latency (ms)</div>
        </div>
        <div className="stat-card stat-orange">
          <div className="stat-value">{Object.values(stats?.detections_by_type || {}).reduce((a: number, b: number) => a + b, 0)}</div>
          <div className="stat-label">Total Detections</div>
        </div>
      </div>

      <div className="page-header">
        <h2>Detections by Type</h2>
      </div>

      <table className="data-table">
        <thead>
          <tr><th>Detection Type</th><th>Count</th><th>Percentage</th></tr>
        </thead>
        <tbody>
          {Object.entries(stats?.detections_by_type || {}).map(([type, count]: [string, number]) => {
            const total = Object.values(stats?.detections_by_type || {}).reduce((a: number, b: number) => a + b, 0);
            const pct = total > 0 ? ((count / total) * 100).toFixed(1) : 0;
            return (
              <tr key={type}>
                <td>{type}</td>
                <td>{count}</td>
                <td>{pct}%</td>
              </tr>
            );
          })}
        </tbody>
      </table>
      {Object.keys(stats?.detections_by_type || {}).length === 0 && <p className="hint">No detection data available.</p>}
    </div>
  );
}

// ---------------- Configuration ----------------

function ConfigPage() {
  const [config, setConfig] = useState<ConfigResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');

  useEffect(() => {
    api.getConfig().then(c => { setConfig(c); setLoading(false); }).catch(err => { setError(err.message || 'Failed to load config'); setLoading(false); });
  }, []);

  if (loading) return <div className="loading">Loading...</div>;

  if (error) return <div className="page"><div className="error">{error}</div></div>;

  return (
    <div className="page">
      <h1>Configuration</h1>

      <div className="page-header">
        <p className="hint">Non-sensitive OrgGuard configuration. Secrets and tokens are never exposed.</p>
      </div>

      <table className="data-table">
        <thead>
          <tr><th>Setting</th><th>Value</th><th>Description</th></tr>
        </thead>
        <tbody>
          <tr>
            <td>OrgGuard Enabled</td>
            <td><span className={`status-badge status-${config?.orgguard_enabled ? 'active' : 'suspended'}`}>{config?.orgguard_enabled ? 'Enabled' : 'Disabled'}</span></td>
            <td>Whether OrgGuard authorization is active</td>
          </tr>
          <tr>
            <td>Audit Enabled</td>
            <td><span className={`status-badge status-${config?.audit_enabled ? 'active' : 'suspended'}`}>{config?.audit_enabled ? 'Enabled' : 'Disabled'}</span></td>
            <td>Whether audit logging is active</td>
          </tr>
          <tr>
            <td>Rate Limit (req/sec)</td>
            <td>{config?.rate_limit_per_sec?.toFixed(1) ?? 'disabled'}</td>
            <td>Requests per second per IP (0 = disabled)</td>
          </tr>
          <tr>
            <td>Rate Limit Burst</td>
            <td>{config?.rate_limit_burst ?? 'disabled'}</td>
            <td>Maximum burst size for rate limiter</td>
          </tr>
          <tr>
            <td>Authentication Required</td>
            <td><span className={`status-badge status-${config?.auth_required ? 'active' : 'suspended'}`}>{config?.auth_required ? 'Yes' : 'No'}</span></td>
            <td>Whether bearer token auth is required</td>
          </tr>
          <tr>
            <td>Approvals Enabled</td>
            <td><span className={`status-badge status-${config?.approvals_enabled ? 'active' : 'suspended'}`}>{config?.approvals_enabled ? 'Enabled' : 'Disabled'}</span></td>
            <td>Whether approval workflow is active</td>
          </tr>
          <tr>
            <td>Redaction Enabled</td>
            <td><span className={`status-badge status-${config?.redact_enabled ? 'active' : 'suspended'}`}>{config?.redact_enabled ? 'Enabled' : 'Disabled'}</span></td>
            <td>Whether content redaction is active</td>
          </tr>
          <tr>
            <td>Require Approvals</td>
            <td><span className={`status-badge status-${config?.require_approvals ? 'active' : 'suspended'}`}>{config?.require_approvals ? 'Enabled' : 'Disabled'}</span></td>
            <td>Whether restricted resources require explicit approval</td>
          </tr>
          <tr>
            <td>Version</td>
            <td>{config?.version}</td>
            <td>OrgGuard API version</td>
          </tr>
        </tbody>
      </table>
    </div>
  );
}

// ---------------- Receipts / Evidence ----------------

function ReceiptsPage() {
  const [receipts, setReceipts] = useState<Receipt[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');

  useEffect(() => {
    loadReceipts();
  }, []);

  const loadReceipts = async () => {
    setError('');
    try {
      const { receipts: data } = await api.listReceipts({ limit: 100 });
      setReceipts(data || []);
    } catch (err: any) {
      setError('Failed to load receipts: ' + (err.message || 'unknown error'));
    } finally {
      setLoading(false);
    }
  };

  if (loading) return <div className="loading">Loading...</div>;

  return (
    <div className="page">
      <h1>Receipts / Evidence</h1>

      {error && <div className="error">{error}</div>}

      <table className="data-table">
        <thead>
          <tr>
            <th>ID</th>
            <th>Action</th>
            <th>Employee</th>
            <th>Resource</th>
            <th>Operation</th>
            <th>Decision</th>
            <th>Signed At</th>
            <th>Policy Version</th>
          </tr>
        </thead>
        <tbody>
          {receipts.map((r) => (
            <tr key={r.id}>
              <td>{r.id}</td>
              <td>{r.action}</td>
              <td>{r.employee_id || '-'}</td>
              <td>{r.resource_id || '-'}</td>
              <td>{r.operation || '-'}</td>
              <td><span className={`verdict-badge verdict-${r.decision}`}>{r.decision}</span></td>
              <td>{new Date(r.signed_at).toLocaleString()}</td>
              <td>{r.policy_hash || '-'}</td>
            </tr>
          ))}
        </tbody>
      </table>
      {receipts.length === 0 && <p className="hint">No receipts found.</p>}
    </div>
  );
}

// ---------------- Health Monitoring ----------------

function HealthPage() {
  const [health, setHealth] = useState<{ healthy: boolean; subsystems: Record<string, boolean> } | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');

  useEffect(() => {
    api.getHealth().then(h => { setHealth(h); setLoading(false); }).catch(err => { setError(err.message || 'Failed to load health'); setLoading(false); });
  }, []);

  if (loading) return <div className="loading">Loading...</div>;

  if (error) return <div className="page"><div className="error">{error}</div></div>;

  return (
    <div className="page">
      <h1>Health Monitoring</h1>

      <div className="page-header">
        <div className={`status-badge status-${health?.healthy ? 'active' : 'suspended'}`} style={{ padding: '0.5rem 1rem', fontSize: '1.1rem', marginRight: '1rem' }}>
          {health?.healthy ? 'HEALTHY' : 'UNHEALTHY'}
        </div>
        <p className="hint">Overall OrgGuard system health status</p>
      </div>

      <div className="stats-grid">
        {Object.entries(health?.subsystems || {}).map(([name, ok]) => (
          <div className="stat-card" key={name}>
            <div className="stat-value">{ok ? 'OK' : 'FAIL'}</div>
            <div className="stat-label">{name.charAt(0).toUpperCase() + name.slice(1)}</div>
          </div>
        ))}
      </div>

      <table className="data-table">
        <thead>
          <tr><th>Subsystem</th><th>Status</th></tr>
        </thead>
        <tbody>
          {Object.entries(health?.subsystems || {}).map(([name, ok]) => (
            <tr key={name}>
              <td>{name.charAt(0).toUpperCase() + name.slice(1)}</td>
              <td><span className={`status-badge status-${ok ? 'active' : 'suspended'}`}>{ok ? 'Healthy' : 'Unhealthy'}</span></td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

// ---------------- Live Monitoring (SSE) ----------------

function LiveMonitoringPage() {
  const [events, setEvents] = useState<any[]>([]);
  const [connected, setConnected] = useState(false);
  const [error, setError] = useState('');

  useEffect(() => {
    void bootstrapDashboardSession();
    const eventSource = new EventSource(`${API_BASE}/stream`, {
      withCredentials: true,
    });

    eventSource.onopen = () => {
      setConnected(true);
      setError('');
    };

    eventSource.onmessage = (event) => {
      try {
        const data = JSON.parse(event.data);
        if (data.type === 'connected' || data.type === 'heartbeat') return;
        setEvents((prev) => {
          if (prev.some((e) => e.id === data.id)) return prev;
          return [data, ...prev].slice(0, 100);
        });
      } catch {
        // ignore parse errors
      }
    };

    eventSource.onerror = () => {
      setConnected(false);
      setError('Connection lost. Reconnecting...');
      eventSource.close();
    };

    return () => {
      eventSource.close();
    };
  }, []);

  return (
    <div className="page">
      <h1>Live Monitoring</h1>

      <div className="page-header">
        <div className={`status-badge status-${connected ? 'active' : 'suspended'}`} style={{ padding: '0.5rem 1rem', fontSize: '1.1rem', marginRight: '1rem' }}>
          {connected ? 'Connected' : 'Disconnected'}
        </div>
        <p className="hint">Live SSE stream of OrgGuard authorization and audit events</p>
      </div>

      {error && <div className="error">{error}</div>}

      <table className="data-table">
        <thead>
          <tr>
            <th>Time</th>
            <th>Event</th>
            <th>Employee</th>
            <th>Resource</th>
            <th>Operation</th>
            <th>Decision</th>
            <th>Source</th>
          </tr>
        </thead>
        <tbody>
          {events.map((e) => (
            <tr key={e.id}>
              <td>{new Date(e.timestamp || Date.now()).toLocaleString()}</td>
              <td>{e.type}</td>
              <td>{e.employee_id || '-'}</td>
              <td>{e.resource_id || '-'}</td>
              <td>{e.operation || '-'}</td>
              <td><span className={`verdict-badge verdict-${e.decision}`}>{e.decision}</span></td>
              <td>{e.source}</td>
            </tr>
          ))}
        </tbody>
      </table>
      {events.length === 0 && connected && <p className="hint">Waiting for live events...</p>}
      {events.length === 0 && !connected && <p className="hint">Not connected to event stream.</p>}
    </div>
  );
}

// ---------------- App ----------------

function App() {
  return (
    <BrowserRouter>
      <ErrorBoundary>
        <Layout>
          <Routes>
            <Route path="/" element={<Dashboard />} />
            <Route path="/employees" element={<EmployeesPage />} />
            <Route path="/departments" element={<DepartmentsPage />} />
            <Route path="/roles" element={<RolesPage />} />
            <Route path="/resources" element={<ResourcesPage />} />
            <Route path="/approvals" element={<ApprovalsPage />} />
            <Route path="/authorize" element={<AuthorizePage />} />
            <Route path="/audit" element={<AuditPage />} />
            <Route path="/policies" element={<PolicyPage />} />
            <Route path="/events" element={<EventsPage />} />
            <Route path="/scanner-stats" element={<ScannerStatsPage />} />
            <Route path="/config" element={<ConfigPage />} />
            <Route path="/receipts" element={<ReceiptsPage />} />
            <Route path="/health" element={<HealthPage />} />
            <Route path="/live-monitoring" element={<LiveMonitoringPage />} />
          </Routes>
        </Layout>
      </ErrorBoundary>
    </BrowserRouter>
  );
}

export default App;
