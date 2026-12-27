// API client for OrgGuard backend
const API_BASE = 'http://localhost:8889/api/v1/orgguard';

export { API_BASE };

export interface Employee {
  id: string;
  name: string;
  email?: string;
  department_id?: string;
  status: 'active' | 'suspended';
  created_at: string;
  updated_at: string;
}

export interface Department {
  id: string;
  name: string;
  description?: string;
  parent_id?: string;
  created_at: string;
  updated_at: string;
}

export interface Role {
  id: string;
  name: string;
  description?: string;
  department_id?: string;
  permissions: string[];
  created_at: string;
  updated_at: string;
}

export interface RoleAssignment {
  id: string;
  employee_id: string;
  role_id: string;
  department_id?: string;
  effective_from: string;
  expires_at?: string;
  created_at: string;
}

export interface Resource {
  id: string;
  name: string;
  description?: string;
  type: string;
  owner_department_id: string;
  sensitivity: 'PUBLIC' | 'INTERNAL' | 'CONFIDENTIAL' | 'RESTRICTED';
  created_at: string;
  updated_at: string;
}

export interface AuthorizationRequest {
  employee_id: string;
  resource_id: string;
  operation: 'READ' | 'WRITE' | 'EXPORT' | 'DELETE';
  department_id?: string;
}

export interface AuthorizationDecision {
  verdict: 'ALLOW' | 'DENY' | 'REDACT' | 'REQUIRE_APPROVAL';
  reason: string;
  employee_id: string;
  resource_id: string;
  operation: string;
  department_id?: string;
  evaluated_at: string;
}

export interface Approval {
  id: string;
  employee_id: string;
  resource_id: string;
  operation: string;
  department_id?: string;
  reason: string;
  status: 'pending' | 'approved' | 'rejected' | 'expired' | 'revoked';
  requested_by: string;
  approved_by?: string;
  rejected_by?: string;
  approved_at?: string;
  rejected_at?: string;
  expires_at?: string;
  effective_from: string;
  created_at: string;
  updated_at: string;
}

export interface AuditEntry {
  id: string;
  employee_id: string;
  employee_name?: string;
  department_id?: string;
  department_name?: string;
  resource_id: string;
  resource_name?: string;
  operation: string;
  decision: string;
  reason: string;
  timestamp: string;
  source: string;
  details?: string;
}

export interface Policy {
  id: string;
  name: string;
  description?: string;
  rule: string;
  effect: string;
  scope?: string[];
  enabled: boolean;
  priority: number;
  created_at: string;
  updated_at: string;
}

export interface Event {
  id: string;
  type: string;
  severity: string;
  employee_id?: string;
  resource_id?: string;
  operation?: string;
  description: string;
  timestamp: string;
  source: string;
  details?: string;
}

export interface ScannerStats {
  scans_per_second: number;
  total_scans: number;
  detections_by_type: Record<string, number>;
  avg_latency_ms: number;
  last_updated: string;
}

export interface ConfigResponse {
  orgguard_enabled: boolean;
  audit_enabled: boolean;
  rate_limit_per_sec?: number;
  rate_limit_burst?: number;
  auth_required: boolean;
  approvals_enabled: boolean;
  redact_enabled: boolean;
  require_approvals: boolean;
  version: string;
}

export interface Receipt {
  id: string;
  action: string;
  employee_id?: string;
  resource_id?: string;
  operation?: string;
  decision: string;
  signed_at: string;
  signature?: string;
  policy_hash?: string;
  evidence_ref?: string;
}

class ApiError extends Error {
  status: number;
  constructor(status: number, message: string) {
    super(message);
    this.status = status;
  }
}

let bootstrapPromise: Promise<void> | null = null;

export function bootstrapDashboardSession(): Promise<void> {
  if (!bootstrapPromise) {
    bootstrapPromise = fetch(`${API_BASE}/dashboard/bootstrap`, {
      credentials: 'include',
    })
      .then(() => {
        // Success - clear cache so future sessions get a fresh bootstrap
        bootstrapPromise = null;
      })
      .catch((error) => {
        // Failure - clear cache so bootstrap can be retried on next request
        bootstrapPromise = null;
        throw error;
      });
  }
  return bootstrapPromise;
}

async function request(path: string, options: RequestInit = {}): Promise<Response> {
  await bootstrapDashboardSession();
  const headers: Record<string, string> = {
    'Content-Type': 'application/json',
    ...(options.headers as Record<string, string>),
  };

  // Add CSRF token on state-changing requests
  const method = (options.method || 'GET').toUpperCase();
  const stateChanging = ['POST', 'PUT', 'PATCH', 'DELETE'].includes(method);
  if (stateChanging) {
    const csrfCookie = document.cookie
      .split('; ')
      .find(row => row.startsWith('csrf_token='));
    if (csrfCookie) {
      headers['X-CSRF-Token'] = csrfCookie.split('=')[1];
    }
  }

  const res = await fetch(`${API_BASE}${path}`, {
    ...options,
    credentials: 'include',
    headers,
  });

  if (!res.ok) {
    let message = `Request failed (${res.status})`;
    try {
      const body = await res.json();
      message = body.error || message;
    } catch {
      // ignore parse errors
    }
    throw new ApiError(res.status, message);
  }
  return res;
}

export const api = {
  session: async () => {
    const res = await request('/session');
    return res.json() as Promise<{ authenticated: boolean; bound: boolean; employee_id: string; employee_name?: string; department_id?: string; designation?: string; can_approve?: boolean }>;
  },

  // Employees
  listEmployees: () => request('/employees').then(r => r.json() as Promise<{ employees: Employee[] }>),
  getEmployee: (id: string) => request(`/employees/${encodeURIComponent(id)}`).then(r => r.json() as Promise<{ employee: Employee }>),
  createEmployee: (body: Partial<Employee>) => request('/employees', { method: 'POST', body: JSON.stringify(body) }).then(r => r.json() as Promise<{ employee: Employee }>),
  updateEmployee: (id: string, body: Partial<Employee>) => request(`/employees/${encodeURIComponent(id)}`, { method: 'PATCH', body: JSON.stringify(body) }).then(r => r.json() as Promise<{ employee: Employee }>),

  // Departments
  listDepartments: () => request('/departments').then(r => r.json() as Promise<{ departments: Department[] }>),
  getDepartment: (id: string) => request(`/departments/${encodeURIComponent(id)}`).then(r => r.json() as Promise<{ department: Department }>),
  createDepartment: (body: Partial<Department>) => request('/departments', { method: 'POST', body: JSON.stringify(body) }).then(r => r.json() as Promise<{ department: Department }>),
  updateDepartment: (id: string, body: Partial<Department>) => request(`/departments/${encodeURIComponent(id)}`, { method: 'PATCH', body: JSON.stringify(body) }).then(r => r.json() as Promise<{ department: Department }>),

  // Roles
  listRoles: () => request('/roles').then(r => r.json() as Promise<{ roles: Role[] }>),
  getRole: (id: string) => request(`/roles/${encodeURIComponent(id)}`).then(r => r.json() as Promise<{ role: Role }>),
  createRole: (body: Partial<Role>) => request('/roles', { method: 'POST', body: JSON.stringify(body) }).then(r => r.json() as Promise<{ role: Role }>),
  updateRole: (id: string, body: Partial<Role>) => request(`/roles/${encodeURIComponent(id)}`, { method: 'PATCH', body: JSON.stringify(body) }).then(r => r.json() as Promise<{ role: Role }>),
  assignRole: (roleId: string, body: { employee_id: string; department_id?: string; effective_from?: string; expires_at?: string }) =>
    request(`/roles/${encodeURIComponent(roleId)}/assign`, { method: 'POST', body: JSON.stringify(body) }).then(r => r.json() as Promise<{ assignment: RoleAssignment }>),
  removeRoleAssignment: (assignmentId: string) => request(`/roles/assignments/${encodeURIComponent(assignmentId)}`, { method: 'DELETE' }).then(r => r.json()),

  // Resources
  listResources: () => request('/resources').then(r => r.json() as Promise<{ resources: Resource[] }>),
  getResource: (id: string) => request(`/resources/${encodeURIComponent(id)}`).then(r => r.json() as Promise<{ resource: Resource }>),
  createResource: (body: Partial<Resource>) => request('/resources', { method: 'POST', body: JSON.stringify(body) }).then(r => r.json() as Promise<{ resource: Resource }>),
  updateResource: (id: string, body: Partial<Resource>) => request(`/resources/${encodeURIComponent(id)}`, { method: 'PATCH', body: JSON.stringify(body) }).then(r => r.json() as Promise<{ resource: Resource }>),

  // Authorization
  authorize: (body: AuthorizationRequest) =>
    request('/authorize', { method: 'POST', body: JSON.stringify(body) }).then(r => r.json() as Promise<{ decision: AuthorizationDecision }>),

  // Audit
  listAudit: (params?: { employee_id?: string; department_id?: string; resource_id?: string; decision?: string; limit?: number; offset?: number }) => {
    const search = new URLSearchParams();
    if (params?.employee_id) search.set('employee_id', params.employee_id);
    if (params?.department_id) search.set('department_id', params.department_id);
    if (params?.resource_id) search.set('resource_id', params.resource_id);
    if (params?.decision) search.set('decision', params.decision);
    if (params?.limit) search.set('limit', String(params.limit));
    if (params?.offset) search.set('offset', String(params.offset));
    return request(`/audit?${search.toString()}`).then(r => r.json() as Promise<{ entries: AuditEntry[]; total: number }>);
  },

  // Approvals
  createApproval: (body: { employee_id: string; resource_id: string; operation: string; department_id?: string; reason: string; requested_by: string; expires_at?: string; effective_from?: string }) =>
    request('/approvals', { method: 'POST', body: JSON.stringify(body) }).then(r => r.json() as Promise<{ approval: Approval }>),
  listApprovals: (params?: { employee_id?: string; status?: string }) => {
    const search = new URLSearchParams();
    if (params?.employee_id) search.set('employee_id', params.employee_id);
    if (params?.status) search.set('status', params.status);
    return request(`/approvals?${search.toString()}`).then(r => r.json() as Promise<{ approvals: Approval[]; total: number }>);
  },
  getApproval: (id: string) =>
    request(`/approvals/${encodeURIComponent(id)}`).then(r => r.json() as Promise<{ approval: Approval }>),
  approveApproval: (id: string, body: { approver_id: string; expires_at?: string }) =>
    request(`/approvals/${encodeURIComponent(id)}/approve`, { method: 'POST', body: JSON.stringify(body) }).then(r => r.json() as Promise<{ approval: Approval }>),
  rejectApproval: (id: string, body: { approver_id: string; reason?: string }) =>
    request(`/approvals/${encodeURIComponent(id)}/reject`, { method: 'POST', body: JSON.stringify(body) }).then(r => r.json() as Promise<{ approval: Approval }>),
  revokeApproval: (id: string, body: { revoked_by: string }) =>
    request(`/approvals/${encodeURIComponent(id)}/revoke`, { method: 'POST', body: JSON.stringify(body) }).then(r => r.json() as Promise<{ approval: Approval }>),

  // Policies
  listPolicies: (params?: { enabled?: string; effect?: string; scope?: string; limit?: number; offset?: number }) => {
    const search = new URLSearchParams();
    if (params?.enabled !== undefined) search.set('enabled', params.enabled);
    if (params?.effect) search.set('effect', params.effect);
    if (params?.scope) search.set('scope', params.scope);
    if (params?.limit) search.set('limit', String(params.limit));
    if (params?.offset) search.set('offset', String(params.offset));
    return request(`/policies?${search.toString()}`).then(r => r.json() as Promise<{ policies: Policy[] }>);
  },
  getPolicy: (id: string) => request(`/policies/${encodeURIComponent(id)}`).then(r => r.json() as Promise<{ policy: Policy }>),
  createPolicy: (body: { name: string; description?: string; rule: string; effect: string; scope?: string[]; enabled?: boolean; priority?: number }) =>
    request('/policies', { method: 'POST', body: JSON.stringify(body) }).then(r => r.json() as Promise<{ policy: Policy }>),
  updatePolicy: (id: string, body: { name?: string; description?: string; rule?: string; effect?: string; scope?: string[]; enabled?: boolean; priority?: number }) =>
    request(`/policies/${encodeURIComponent(id)}`, { method: 'PATCH', body: JSON.stringify(body) }).then(r => r.json() as Promise<{ policy: Policy }>),
  deletePolicy: (id: string) => request(`/policies/${encodeURIComponent(id)}`, { method: 'DELETE' }).then(r => r.json()),

  // Security Events
  listEvents: (params?: { type?: string; severity?: string; employee?: string; limit?: number; offset?: number }) => {
    const search = new URLSearchParams();
    if (params?.type) search.set('type', params.type);
    if (params?.severity) search.set('severity', params.severity);
    if (params?.employee) search.set('employee', params.employee);
    if (params?.limit) search.set('limit', String(params.limit));
    if (params?.offset) search.set('offset', String(params.offset));
    return request(`/events?${search.toString()}`).then(r => r.json() as Promise<{ events: Event[]; total: number }>);
  },

  // Scanner Statistics
  scannerStats: () => request('/scanner/stats').then(r => r.json() as Promise<ScannerStats>),

  // Configuration
  getConfig: () => request('/config').then(r => r.json() as Promise<ConfigResponse>),

  // Receipts/Evidence
  listReceipts: (params?: { employee_id?: string; decision?: string; limit?: number; offset?: number }) => {
    const search = new URLSearchParams();
    if (params?.employee_id) search.set('employee_id', params.employee_id);
    if (params?.decision) search.set('decision', params.decision);
    if (params?.limit) search.set('limit', String(params.limit));
    if (params?.offset) search.set('offset', String(params.offset));
    return request(`/receipts?${search.toString()}`).then(r => r.json() as Promise<{ receipts: Receipt[]; total: number }>);
  },

  // Health
  getHealth: () => request('/health').then(r => r.json() as Promise<{ healthy: boolean; subsystems: Record<string, boolean> }>),
};

export default api;
