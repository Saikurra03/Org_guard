import React, { useState, useEffect, useRef, useCallback } from 'react';
import Markdown from './Markdown';
import * as I from './Icons';
import './App.css';

const AGENT_API_BASE = 'http://127.0.0.1:8081';

interface CodeProposal {
  target_file: string;
  diff: string;
  content: string;
  explanation: string;
}

interface ApplyResult {
  applied: boolean;
  target_file: string;
  backup_file?: string;
  bytes: number;
}

interface ExecutionResult {
  command: string;
  exit_code: number;
  passed: boolean;
  output: string;
  summary: string;
}

interface DataResult {
  verdict: string;
  reason: string;
  dataset: string;
  columns: string[];
  rows: Record<string, unknown>[];
  redacted_columns?: string[];
  aggregation?: string;
  summary?: string;
  row_count?: number;
}

interface Approval {
  id: string;
  employee_id: string;
  resource_id: string;
  operation: string;
  reason?: string;
  status: string;
  requested_by: string;
  created_at?: string;
}

interface Employee {
  id: string;
  name: string;
  email?: string;
  department_id?: string;
  department?: string;
  designation?: string;
  role?: string;
  status?: string;
  permissions?: string[];
}

interface ChatMessage {
  id: number;
  text: string;
  sender: 'user' | 'agent';
  verdict?: string;
  reason?: string;
  employee_id?: string;
  department_id?: string;
  resource_id?: string;
  operation?: string;
  approval_id?: string;
  task_id?: string;
  intent?: string;
  confidence?: number;
  code_proposal?: CodeProposal;
  apply_result?: ApplyResult;
  test_result?: ExecutionResult;
  data_result?: DataResult;
  resumed?: boolean;
  conversation_id?: string;
}

interface Notification {
  id: string;
  type: string;
  approvalId?: string;
  employeeId?: string;
  departmentId?: string;
  resourceId?: string;
  operation?: string;
  reason?: string;
  status?: string;
  timestamp: string;
  read: boolean;
}

interface ChatSession {
  id: string;
  title: string;
  created_at: string;
  message_count: number;
  last_activity: string;
}

interface ProviderStatus {
  name: string;
  model: string;
  enabled: boolean;
  connected: boolean;
  priority: number;
  last_error?: string;
  fallback_activated?: boolean;
}

interface AIConfig {
  primary_provider: string;
  fallback_enabled: boolean;
  mode: string;
  active_provider: string;
  fallback_activated?: boolean;
  providers: ProviderStatus[];
}

type PermissionKey =
  | 'employee:manage' | 'employee:read' | 'department:manage' | 'department:read'
  | 'role:manage' | 'role:read' | 'resource:read' | 'resource:write'
  | 'resource:export' | 'resource:delete' | 'policy:manage' | 'audit:read' | 'approval:manage';

const PERMISSION_META: Record<PermissionKey, { label: string; tip: string; icon: React.ReactNode }> = {
  'employee:manage': { label: 'Manage employees', tip: 'Create and update employee records', icon: <I.UserIcon size={15} /> },
  'employee:read': { label: 'View employees', tip: 'Read employee directory information', icon: <I.UserIcon size={15} /> },
  'department:manage': { label: 'Manage departments', tip: 'Configure departments and hierarchy', icon: <I.SlidersIcon size={15} /> },
  'department:read': { label: 'View departments', tip: 'Read department information', icon: <I.SlidersIcon size={15} /> },
  'role:manage': { label: 'Manage roles', tip: 'Assign roles and permissions', icon: <I.LockIcon size={15} /> },
  'role:read': { label: 'View roles', tip: 'Inspect roles and assignments', icon: <I.LockIcon size={15} /> },
  'resource:read': { label: 'View data', tip: 'Read authorized departmental data', icon: <I.EyeViewIcon size={15} /> },
  'resource:write': { label: 'Edit data & code', tip: 'Create and modify authorized resources', icon: <I.EditIcon size={15} /> },
  'resource:export': { label: 'Export data', tip: 'Export authorized records and reports', icon: <I.ExportIcon size={15} /> },
  'resource:delete': { label: 'Delete data', tip: 'Remove authorized resources', icon: <I.TrashIcon size={15} /> },
  'policy:manage': { label: 'Manage policies', tip: 'Configure security policies', icon: <I.ShieldIcon size={15} /> },
  'audit:read': { label: 'View audit log', tip: 'Inspect authorization decisions', icon: <I.ClockIcon size={15} /> },
  'approval:manage': { label: 'Approve requests', tip: 'Approve or reject elevated access requests', icon: <I.CheckCircleIcon size={15} /> },
};

const DEPARTMENT_META: Record<string, { name: string; color: string }> = {
  'dept-dev': { name: 'Development', color: '#2563eb' },
  'dept-hr': { name: 'Human Resources', color: '#0891b2' },
  'dept-finance': { name: 'Finance', color: '#0369a1' },
  'dept-testing': { name: 'Testing & QA', color: '#1d4ed8' },
};

const SUGGESTIONS: { prompt: string; title: string; hint: string; dept: string; icon: React.ReactNode }[] = [
  { prompt: 'Create a login page with a blue login button', title: 'Build a login page', hint: 'Generate UI code & live preview', dept: 'dept-dev', icon: <I.CodeIcon size={20} /> },
  { prompt: 'Show employees who joined in 2025', title: '2025 joiners', hint: 'Query employee records', dept: 'dept-hr', icon: <I.UserIcon size={20} /> },
  { prompt: 'Find employees in Development', title: 'Development team', hint: 'Department-wise directory', dept: 'dept-hr', icon: <I.DatabaseIcon size={20} /> },
  { prompt: 'Who receives the highest salary?', title: 'Highest salary', hint: 'Salary insights from payroll', dept: 'dept-finance', icon: <I.SparkleIcon size={20} /> },
  { prompt: 'Calculate average salary', title: 'Average salary', hint: 'Computed from employee records', dept: 'dept-finance', icon: <I.DatabaseIcon size={20} /> },
  { prompt: 'Test the login page', title: 'Test login page', hint: 'Run allowlisted validation', dept: 'dept-testing', icon: <I.CheckCircleIcon size={20} /> },
  { prompt: 'Generate test cases for login', title: 'Test cases', hint: 'Review QA test plan', dept: 'dept-testing', icon: <I.ClockIcon size={20} /> },
];

function friendlyError(text: string): string {
  const lower = text.toLowerCase();
  if (lower.includes('all ai providers failed') || lower.includes('authentication failed') || lower.includes('no ai providers')) {
    return 'The AI provider is currently unavailable. Your request was not executed — please try again shortly.';
  }
  if (lower.includes('rate limit') || lower.includes('402') || lower.includes('429')) {
    return 'The AI provider has reached its rate or credit limit. Please try again in a moment.';
  }
  return text;
}

function verdictLabel(v?: string): string {
  switch (v) {
    case 'ALLOW': return 'Approved';
    case 'DENY': return 'Blocked';
    case 'REDACT': return 'Redacted';
    case 'REQUIRE_APPROVAL': return 'Approval required';
    case 'CLARIFY': return 'Need a detail';
    default: return v || '';
  }
}

function relativeTime(timestamp: string): string {
  const d = new Date(timestamp);
  if (isNaN(d.getTime())) return '';
  const now = new Date();
  const diffMs = now.getTime() - d.getTime();
  const diffSec = Math.floor(diffMs / 1000);
  const diffMin = Math.floor(diffSec / 60);
  const diffHour = Math.floor(diffMin / 60);
  const diffDay = Math.floor(diffHour / 24);

  if (diffSec < 60) return 'Just now';
  if (diffMin < 60) return `${diffMin} minute${diffMin > 1 ? 's' : ''} ago`;
  if (diffHour < 24) return `${diffHour} hour${diffHour > 1 ? 's' : ''} ago`;
  if (diffDay === 1) return 'Yesterday';
  if (diffDay < 7) return `${diffDay} days ago`;
  return d.toLocaleDateString(undefined, { month: 'short', day: 'numeric', year: diffDay > 365 ? 'numeric' : undefined });
}

function App() {
  const [employeeId, setEmployeeId] = useState('');
  const [token, setToken] = useState('');
  const [showToken, setShowToken] = useState(false);
  const [loginLoading, setLoginLoading] = useState(false);
  const [employee, setEmployee] = useState<Employee | null>(null);
  const [messages, setMessages] = useState<ChatMessage[]>([]);
  const [input, setInput] = useState('');
  const [loading, setLoading] = useState(false);
  const [progressStage, setProgressStage] = useState('Thinking');
  const [errMsg, setErrMsg] = useState('');
  const [approvals, setApprovals] = useState<Approval[]>([]);
  const [approvalsLoading, setApprovalsLoading] = useState(false);
  const [aiConfigured, setAiConfigured] = useState<boolean | null>(null);
  const [aiMode, setAiMode] = useState<string>('');
  const [aiModel, setAiModel] = useState<string>('');
  const [aiStatus, setAiStatus] = useState<AIConfig | null>(null);
  const [notifications, setNotifications] = useState<Notification[]>([]);
  const [notificationPanelOpen, setNotificationPanelOpen] = useState(false);
  const [toasts, setToasts] = useState<Notification[]>([]);
  const [sseConnected, setSseConnected] = useState(false);
  const [sidebarOpen, setSidebarOpen] = useState(false);
  const [rightPanelOpen, setRightPanelOpen] = useState(false);
  const [chats, setChats] = useState<ChatSession[]>([]);
  const [activeChatId, setActiveChatId] = useState<string | null>(null);
  const [currentConversationId, setCurrentConversationId] = useState<string | null>(null);
  const [codePreviewOpen, setCodePreviewOpen] = useState(false);
  const [previewContent, setPreviewContent] = useState({ html: '', title: '' });
  const [pendingConfirm, setPendingConfirm] = useState<{ prompt: string; operation: string } | null>(null);
  const [confirmApplyMsg, setConfirmApplyMsg] = useState<ChatMessage | null>(null);
  const messagesEndRef = useRef<HTMLDivElement>(null);
  const textareaRef = useRef<HTMLTextAreaElement>(null);
  const chatEventsRef = useRef<EventSource | null>(null);

  useEffect(() => {
    messagesEndRef.current?.scrollIntoView({ behavior: 'smooth' });
  }, [messages, loading, pendingConfirm, confirmApplyMsg]);

  const handleLogin = async (e: React.FormEvent) => {
    e.preventDefault();
    setErrMsg('');
    if (!employeeId.trim() || !token.trim()) {
      setErrMsg('Enter your Employee ID and Access Token to continue.');
      return;
    }
    setLoginLoading(true);
    try {
      const response = await fetch(`${AGENT_API_BASE}/login`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ employee_id: employeeId.trim(), token: token.trim() }),
      });
      if (!response.ok) {
        setErrMsg(response.status === 401
          ? 'Your employee-bound access token was not recognized. Sign in with the token provisioned for this Employee ID.'
          : 'We could not verify those details. Check your Employee ID and Access Token, then try again.');
        return;
      }
      const data = await response.json();
      if (data.valid) {
        setEmployee({
          id: data.employee_id, name: data.name, email: data.email,
          department_id: data.department_id, designation: data.designation,
          status: data.status, permissions: data.permissions,
        });
        setApprovals([]);
        loadApprovals();
        checkAIConfig();
        connectSSE(token.trim());
        connectChatEvents(data.employee_id, token.trim());
        loadChatHistory(data.employee_id, token.trim());
        setActiveChatId('chat-' + Date.now());
        setCurrentConversationId('conv-' + Date.now());
      } else {
        setErrMsg('Those credentials were not recognized. Please check and try again.');
      }
    } catch {
      let agentUp = false;
      let orgUp = false;
      try { agentUp = (await fetch(`${AGENT_API_BASE}/health`)).ok; } catch { /* ignore */ }
      try { orgUp = (await fetch(`http://127.0.0.1:8889/api/v1/orgguard/health`)).ok; } catch { /* ignore */ }
      if (!agentUp && !orgUp) {
        setErrMsg('Neither service is running. Start OrgGuard API (:8889) and the AI Agent (:8081), then try again.');
      } else if (!orgUp) {
        setErrMsg('OrgGuard API on port 8889 is not reachable. Start orgguard-api.exe, then try again.');
      } else {
        setErrMsg('AI Agent server on port 8081 is not reachable. Start agent-server.exe, then try again.');
      }
    } finally {
      setLoginLoading(false);
    }
  };

  const checkAIConfig = async () => {
    try {
      const response = await fetch(`${AGENT_API_BASE}/config/ai`);
      if (response.ok) {
        const data: AIConfig = await response.json();
        setAiStatus(data);
        setAiConfigured(data.mode !== 'offline');
        setAiMode(data.mode || 'live');
        setAiModel(data.active_provider || 'unknown');
      }
    } catch {
      // ignore
    }
  };

  const copyText = async (text: string) => {
    try { await navigator.clipboard.writeText(text); } catch { /* clipboard unavailable */ }
  };

  const connectSSE = (authToken: string) => {
    try {
      const eventSource = new EventSource(`${AGENT_API_BASE.replace('8081', '8889')}/api/v1/orgguard/stream?token=${authToken}`);
      eventSource.onopen = () => setSseConnected(true);
      eventSource.onmessage = (event) => {
        try {
          const data = JSON.parse(event.data);
          if (data.type === 'connected' || data.type === 'heartbeat') return;
          const notification: Notification = {
            id: data.id, type: data.decision || data.type, approvalId: data.id,
            employeeId: data.employee_id, departmentId: data.department_id,
            resourceId: data.resource_id, operation: data.operation,
            reason: data.reason || data.details || '', status: data.decision,
            timestamp: data.timestamp || new Date().toISOString(), read: false,
          };
          setNotifications(prev => [notification, ...prev].slice(-50));
          setToasts(prev => {
            const next = [notification, ...prev].slice(-6);
            setTimeout(() => setToasts(curr => curr.filter(t => t.id !== notification.id)), 8000);
            return next;
          });
          if (data.decision === 'REQUIRE_APPROVAL' || data.decision === 'ALLOW' || data.decision === 'DENY') {
            loadApprovals();
          }
        } catch { /* ignore */ }
      };
      eventSource.onerror = () => { setSseConnected(false); eventSource.close(); };
    } catch { /* SSE unsupported */ }
  };

  const connectChatEvents = (empId: string, authToken: string) => {
    chatEventsRef.current?.close();
    try {
      const source = new EventSource(`${AGENT_API_BASE}/chat/events?employee_id=${encodeURIComponent(empId)}&token=${encodeURIComponent(authToken)}`);
      chatEventsRef.current = source;
      const handle = (event: MessageEvent) => {
        try {
          const ev = JSON.parse(event.data);
          if (ev.type === 'connected' || ev.type === 'heartbeat') return;
          const approver = ev.approved_by_name || ev.approved_by || 'an authorized approver';
          const rejecter = ev.rejected_by_name || ev.rejected_by || 'an authorized approver';
          if (ev.type === 'task_resumed') {
            setMessages(prev => {
              if (prev.some(m => m.approval_id === ev.approval_id && m.resumed)) return prev;
              return [...prev, {
                id: Date.now() + 10,
                text: `Approved by ${approver} — your original task resumed automatically.\n\n${friendlyError(ev.result || '')}`,
                sender: 'agent',
                verdict: 'ALLOW',
                reason: `Approved by ${approver} via ${ev.approval_id}`,
                approval_id: ev.approval_id,
                task_id: ev.task_id,
                code_proposal: ev.code_proposal,
                test_result: ev.test_result,
                data_result: ev.data_result,
                resumed: true,
              }];
            });
          } else if (ev.type === 'task_rejected') {
            setMessages(prev => {
              if (prev.some(m => m.approval_id === ev.approval_id && m.verdict === 'DENY')) return prev;
              return [...prev, {
                id: Date.now() + 11,
                text: `Your request ${ev.approval_id} was rejected by ${rejecter}. No action was executed.`,
                sender: 'agent',
                verdict: 'DENY',
                reason: `Rejected by ${rejecter}`,
                approval_id: ev.approval_id,
                task_id: ev.task_id,
              }];
            });
          }
          void checkAIConfig();
          loadApprovals();
        } catch { /* ignore parse errors */ }
      };
      source.addEventListener('task_resumed', handle as EventListener);
      source.addEventListener('task_rejected', handle as EventListener);
    } catch { /* SSE unsupported */ }
  };

  const loadApprovals = async () => {
    if (!employee) return;
    setApprovalsLoading(true);
    try {
      const response = await fetch(`${AGENT_API_BASE}/approvals?employee_id=${employee.id}&status=pending`, {
        headers: { Authorization: 'Bearer ' + token },
      });
      if (response.ok) {
        const data = await response.json();
        setApprovals(data.approvals || []);
      }
    } catch { /* ignore */ } finally { setApprovalsLoading(false); }
  };

  const loadConversations = async (empId: string, authToken: string) => {
    try {
      const response = await fetch(`${AGENT_API_BASE}/chat/conversations?employee_id=${encodeURIComponent(empId)}&token=${encodeURIComponent(authToken)}`);
      if (response.ok) {
        const data = await response.json();
        const convs = data.conversations || [];
        setChats(convs.map((c: any) => ({
          id: c.id,
          title: c.title,
          created_at: c.created_at,
          message_count: c.message_count,
          last_activity: c.last_activity,
        })));
      }
    } catch { /* ignore conversation load errors */ }
  };

  const loadChatHistory = async (empId: string, authToken: string) => {
    await loadConversations(empId, authToken);
    try {
      const response = await fetch(`${AGENT_API_BASE}/chat/history?employee_id=${encodeURIComponent(empId)}&token=${encodeURIComponent(authToken)}`);
      if (response.ok) {
        const data = await response.json();
        const turns = data.turns || [];
        setMessages(prev => {
          if (prev.length > 0) return prev;
          return turns.map((t: any, i: number) => ({
            id: -(i + 1),
            text: t.content,
            sender: t.role === 'user' ? 'user' : 'agent',
            verdict: t.role === 'assistant' ? (t.verdict || 'ALLOW') : undefined,
            resumed: false,
            conversation_id: t.conversation_id || 'default',
          }));
        });
      }
    } catch { /* ignore history load errors */ }
  };

  const sendPrompt = useCallback(async (promptText: string) => {
    if (!promptText.trim() || !employee) return;
    setErrMsg('');
    setLoading(true);
    setProgressStage('Thinking');
    const stageTimer = setTimeout(() => setProgressStage('Running your task'), 900);

    setMessages(prev => [...prev, {
      id: Date.now(), text: promptText, sender: 'user',
      employee_id: employee.id, department_id: employee.department_id,
      conversation_id: currentConversationId || undefined,
    }]);
    setInput('');
    if (textareaRef.current) textareaRef.current.style.height = 'auto';

    try {
      const response = await fetch(`${AGENT_API_BASE}/chat`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          employee_id: employee.id, token: token, prompt: promptText,
          department_id: employee.department_id,
          conversation_id: currentConversationId || undefined,
        }),
      });
      if (!response.ok) {
        if (response.status === 401) {
          handleLogout();
          setErrMsg('Session expired or access token not recognized. Please sign in again with your bound employee token.');
          return;
        }
        let detail = '';
        try {
          const errBody = await response.json();
          detail = errBody.error || '';
        } catch { /* ignore parse errors */ }
        setErrMsg(`Request failed (${response.status})${detail ? ': ' + detail : ''}. Try again; if it persists, check that OrgGuard API (:8889) and Agent (:8081) are running.`);
        return;
      }
      const data = await response.json();
      void checkAIConfig();
      const resultText = friendlyError(data.result || data.reason || 'No response');
      setMessages(prev => [...prev, {
        id: Date.now() + 1, text: resultText, sender: 'agent',
        verdict: data.verdict, reason: data.reason,
        employee_id: data.employee_id, department_id: data.department_id,
        resource_id: data.resource_id, operation: data.operation,
        approval_id: data.approval_id, task_id: data.task_id,
        intent: data.intent, confidence: data.confidence,
        code_proposal: data.code_proposal, apply_result: data.apply_result,
        test_result: data.test_result, data_result: data.data_result,
        resumed: data.resumed,
        conversation_id: currentConversationId || undefined,
      }]);
      if (data.approval_id) {
        setApprovals(prev => [...prev, {
          id: data.approval_id, employee_id: employee.id,
          resource_id: data.resource_id || 'unknown', operation: data.operation || 'unknown',
          reason: data.reason || '', status: 'pending', requested_by: employee.id,
          created_at: new Date().toISOString(),
        }]);
      }
    } catch {
      setErrMsg('Unable to reach the agent server. Please try again.');
    } finally {
      clearTimeout(stageTimer);
      setLoading(false);
    }
  }, [employee, token]);

  const handleSend = (e?: React.FormEvent) => {
    if (e) e.preventDefault();
    const promptText = input.trim();
    if (!promptText || !employee || loading) return;
    const low = promptText.toLowerCase();
    if (/\b(export|delete|remove)\b/.test(low)) {
      setPendingConfirm({
        prompt: promptText,
        operation: /\b(delete|remove)\b/.test(low) ? 'Delete' : 'Export',
      });
      return;
    }
    void sendPrompt(promptText);
  };

  const handleKeyDown = (e: React.KeyboardEvent<HTMLTextAreaElement>) => {
    if (e.key === 'Enter' && !e.shiftKey) {
      e.preventDefault();
      handleSend();
    }
  };

  const handleApprove = async (approval: Approval) => {
    setApprovalsLoading(true);
    try {
      const response = await fetch(`${AGENT_API_BASE}/approvals/${approval.id}/approve`, {
        method: 'POST', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ approver_id: employee?.id, token: token }),
      });
      if (response.ok) {
        const result = await response.json();
        setApprovals(prev => prev.filter(a => a.id !== approval.id));
        setNotifications(prev => prev.map(n => n.approvalId === approval.id ? { ...n, status: 'approved', type: 'approval_approved', read: true } : n));
        setToasts(prev => prev.map(t => t.approvalId === approval.id ? { ...t, status: 'approved', type: 'approval_approved', read: true } : t));
        if (result.resumed && result.result) {
          const approver = result.approved_by_name || result.approved_by || 'an authorized approver';
          setMessages(prev => [...prev, {
            id: Date.now() + 2,
            text: `Approved by ${approver} — your original task resumed automatically.\n\n${friendlyError(result.result)}`,
            sender: 'agent', verdict: 'ALLOW', reason: `Approved by ${approver} via ${approval.id}`,
            approval_id: approval.id, task_id: result.task_id,
            code_proposal: result.code_proposal, test_result: result.test_result,
            data_result: result.data_result, resumed: true,
            conversation_id: currentConversationId || undefined,
          }]);
        } else if (result.execution_error) {
          setErrMsg('Approved, but execution failed: ' + result.execution_error);
        }
      } else {
        setErrMsg('Could not approve that request. You may not have permission, or it was already handled.');
      }
    } catch {
      setErrMsg('Unable to reach the agent server.');
    } finally { setApprovalsLoading(false); }
  };

  const handleReject = async (approval: Approval) => {
    setApprovalsLoading(true);
    try {
      const response = await fetch(`${AGENT_API_BASE}/approvals/${approval.id}/reject`, {
        method: 'POST', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ approver_id: employee?.id, token: token, reason: 'Rejected by operator' }),
      });
      if (response.ok) {
        setApprovals(prev => prev.filter(a => a.id !== approval.id));
        setNotifications(prev => prev.map(n => n.approvalId === approval.id ? { ...n, status: 'rejected', type: 'approval_rejected', read: true } : n));
        setToasts(prev => prev.map(t => t.approvalId === approval.id ? { ...t, status: 'rejected', type: 'approval_rejected', read: true } : t));
      } else {
        setErrMsg('Could not reject that request.');
      }
    } catch {
      setErrMsg('Unable to reach the agent server.');
    } finally { setApprovalsLoading(false); }
  };

  const handleApply = async (msg: ChatMessage) => {
    if (!msg.task_id || !employee) return;
    setConfirmApplyMsg(null);
    setErrMsg('');
    try {
      const response = await fetch(`${AGENT_API_BASE}/chat/tasks/${msg.task_id}/apply`, {
        method: 'POST', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ employee_id: employee.id, token: token }),
      });
      const data = await response.json();
      if (!response.ok) {
        setErrMsg(data.error || 'Could not apply the change. Authorization may be required.');
        return;
      }
      const applied: ApplyResult = data.apply_result;
      setMessages(prev => [...prev, {
        id: Date.now() + 3,
        text: `Applied the authorized change to \`${applied.target_file}\` (${applied.bytes} bytes). Validation completed.`,
        sender: 'agent', verdict: 'ALLOW',
        reason: 'Applied after confirmation and re-authorization',
        task_id: msg.task_id, apply_result: applied,
      }]);
    } catch {
      setErrMsg('Unable to reach the agent server.');
    }
  };

  const handlePreviewCode = (content: string, targetFile: string) => {
    setPreviewContent({ html: content, title: targetFile });
    setCodePreviewOpen(true);
  };

  const handleLogout = () => {
    setEmployee(null); setToken(''); setEmployeeId(''); setMessages([]);
    setApprovals([]); setErrMsg(''); setAiConfigured(null); setNotifications([]);
    setToasts([]); setSseConnected(false); setNotificationPanelOpen(false);
    setActiveChatId(null); setSidebarOpen(false); setRightPanelOpen(false);
    setPendingConfirm(null); setConfirmApplyMsg(null); setShowToken(false);
    chatEventsRef.current?.close();
    chatEventsRef.current = null;
  };

  const hasPermission = (permission: string) => employee?.permissions?.includes(permission) || false;
  const unreadCount = notifications.filter(n => !n.read).length;
  const pendingApprovalsCount = approvals.filter(a => a.status === 'pending').length;

  const department = employee ? (DEPARTMENT_META[employee.department_id || ''] || { name: employee.department_id?.replace('dept-', '') || 'General', color: '#2563eb' }) : null;
  const suggestions = employee
    ? SUGGESTIONS.filter(s => s.dept === employee.department_id || hasPermission('resource:read'))
        .sort((a, b) => (b.dept === employee.department_id ? 1 : 0) - (a.dept === employee.department_id ? 1 : 0))
        .slice(0, 6)
    : [];
  const quickReplies = ['What can you do?', 'Show employees who joined in 2025', 'Calculate average salary', 'Test the login page'];

  return (
    <div className="app">
      {/* LOGIN SCREEN */}
      {!employee && (
        <div className="login-page">
          <section className="login-brand" aria-label="About OrgGuard Agent">
            <div className="brand-top">
              <div className="brand-mark"><I.ShieldIcon size={28} /></div>
              <span className="brand-wordmark">OrgGuard Agent</span>
            </div>
            <div className="brand-body">
              <span className="brand-eyebrow">Your departmental AI assistant</span>
              <h1>Work smarter, within<br />the bounds of trust.</h1>
              <p>Ask questions, build interfaces and run reports — every action checked against your role and department before it runs.</p>
              <ul className="brand-benefits">
                <li><span className="benefit-icon"><I.ShieldIcon size={18} /></span><div><strong>Protected by OrgGuard</strong><span>Authorization verified on every request</span></div></li>
                <li><span className="benefit-icon"><I.DatabaseIcon size={18} /></span><div><strong>Real organizational data</strong><span>Answers grounded in your permitted records</span></div></li>
                <li><span className="benefit-icon"><I.CheckCircleIcon size={18} /></span><div><strong>Approval when needed</strong><span>Restricted tasks pause for a human decision</span></div></li>
              </ul>
            </div>
            <div className="brand-footer">Enterprise-grade access control · Department-aware assistance</div>
          </section>

          <section className="login-form-side">
            <div className="login-form-card">
              <div className="login-form-heading">
                <h2>Welcome back</h2>
                <p>Sign in with your employee credentials to continue.</p>
              </div>
              <form onSubmit={handleLogin} className="login-form" noValidate>
                <div className="field">
                  <label htmlFor="employee-id">Employee ID</label>
                  <div className="field-control">
                    <span className="field-icon"><I.UserIcon size={18} /></span>
                    <input id="employee-id" type="text" value={employeeId}
                      onChange={(e) => setEmployeeId(e.target.value)}
                      placeholder="e.g. emp-dev-1" autoComplete="username" disabled={loginLoading} />
                  </div>
                </div>
                <div className="field">
                  <label htmlFor="access-token">Access Token</label>
                  <div className="field-control">
                    <span className="field-icon"><I.KeyIcon size={18} /></span>
                    <input id="access-token" type={showToken ? 'text' : 'password'} value={token}
                      onChange={(e) => setToken(e.target.value)}
                      placeholder="Enter your access token" autoComplete="current-password" disabled={loginLoading} />
                    <button type="button" className="field-toggle" onClick={() => setShowToken(!showToken)}
                      aria-label={showToken ? 'Hide access token' : 'Show access token'} title={showToken ? 'Hide token' : 'Show token'}>
                      {showToken ? <I.EyeOffIcon size={18} /> : <I.EyeIcon size={18} />}
                    </button>
                  </div>
                  <p className="field-help">Provisioned by your OrgGuard administrator through <code>ORGGUARD_EMPLOYEE_TOKENS</code> for this Employee ID.</p>
                </div>
                {errMsg && <div className="login-error" role="alert"><I.AlertIcon size={18} /><span>{errMsg}</span></div>}
                <button type="submit" className="btn-primary login-submit" disabled={loginLoading}>
                  {loginLoading ? <><span className="spinner" /> Signing you in…</> : <>Sign In <I.ChevronRightIcon size={18} /></>}
                </button>
              </form>
              <div className="login-note"><I.LockIcon size={15} /> Your access token stays in this session and is never shown in chat.</div>
            </div>
          </section>
        </div>
      )}

      {/* CHAT INTERFACE */}
      {employee && (
        <div className="main-layout">
          {sidebarOpen && <div className="sidebar-backdrop" onClick={() => setSidebarOpen(false)} />}
          <aside className={`sidebar ${sidebarOpen ? 'sidebar-open' : ''}`} aria-label="Navigation">
            <div className="sidebar-top">
              <div className="sidebar-brand">
                <span className="brand-mark brand-mark-sm"><I.ShieldIcon size={18} /></span>
                <span className="brand-wordmark">OrgGuard</span>
                <button className="icon-btn sidebar-close" onClick={() => setSidebarOpen(false)} aria-label="Close menu"><I.XIcon size={18} /></button>
              </div>
              <button className="btn-new-chat" onClick={() => {
                setMessages([]); setActiveChatId(null); setPendingConfirm(null); setConfirmApplyMsg(null); setSidebarOpen(false);
                setCurrentConversationId('conv-' + Date.now());
              }}>
                <I.PlusIcon size={18} /> New Chat
              </button>
            </div>

            <div className="sidebar-scroll">
              <div className="profile-card">
                <div className="profile-avatar">{(employee.name || employee.id).slice(0, 1).toUpperCase()}</div>
                <div className="profile-details">
                  <div className="profile-name">{employee.name || employee.id}</div>
                  <div className="profile-id">{employee.id}</div>
                  <div className="profile-dept"><span className="dept-dot" style={{ background: department?.color }} />{department?.name} · {employee.designation || employee.role || 'Member'}</div>
                </div>
              </div>

              <div className="sidebar-group">
                <div className="sidebar-label">Recent Chats</div>
                {chats.length === 0 ? (
                  <p className="sidebar-muted">Your conversations will appear here</p>
                ) : chats.map(chat => {
                  const isActive = currentConversationId === chat.id;
                  return (
                    <button key={chat.id} className={`chat-link ${isActive ? 'active' : ''}`} onClick={() => {
                      setCurrentConversationId(chat.id);
                      setActiveChatId(chat.id);
                      // Filter messages for this conversation
                      const filtered = messages.filter(m => m.conversation_id === chat.id || m.conversation_id === undefined);
                      setMessages(filtered);
                    }}>
                      <I.MessageIcon size={16} />
                      <div className="chat-link-content">
                        <span className="chat-link-title">{chat.title}</span>
                        <span className="chat-link-time">{relativeTime(chat.last_activity)}</span>
                      </div>
                    </button>
                  );
                })}
              </div>

              <div className="sidebar-group">
                <div className="sidebar-label">Your Permissions</div>
                <div className="permission-list">
                  {(employee.permissions || []).map(p => {
                    const meta = PERMISSION_META[p as PermissionKey];
                    return (
                      <div key={p} className="permission-chip" title={meta ? meta.tip : p}>
                        {meta ? meta.icon : <I.LockIcon size={15} />}
                        <span>{meta ? meta.label : p}</span>
                      </div>
                    );
                  })}
                </div>
              </div>
            </div>

            <div className="sidebar-bottom">
              <button className="btn-signout" onClick={handleLogout}><I.LogOutIcon size={17} /> Sign Out</button>
            </div>
          </aside>

          <main className="main-content">
            <header className="chat-header">
              <div className="chat-header-left">
                <button className="icon-btn menu-btn" onClick={() => setSidebarOpen(true)} aria-label="Open menu"><I.MenuIcon size={20} /></button>
                <div>
                  <h1>OrgGuard Agent</h1>
                  <p>{department?.name} workspace · {aiModel || 'AI'}</p>
                </div>
              </div>
              <div className="chat-header-actions">
                <span className={`live-pill ${sseConnected ? 'online' : ''}`}><span className="status-dot" />{sseConnected ? 'Live' : 'Offline'}</span>
                <button className={`icon-btn ${rightPanelOpen ? 'active' : ''}`} onClick={() => setRightPanelOpen(!rightPanelOpen)} aria-label="Toggle controls panel" title="Controls">
                  <I.SlidersIcon size={19} />
                </button>
              </div>
            </header>

            <div className="chat-scroll">
              <div className="chat-column">
                {messages.length === 0 && (
                  <div className="welcome">
                    <div className="welcome-icon"><I.SparkleIcon size={28} /></div>
                    <h2>Hello, {employee.name || employee.id}</h2>
                    <p>I can help with {department?.name} tasks — from building interfaces to querying records and running tests, all within your permissions.</p>
                    <div className="suggestion-grid">
                      {suggestions.map(s => (
                        <button key={s.prompt} className="suggestion-card" onClick={() => void sendPrompt(s.prompt)}>
                          <span className="suggestion-icon">{s.icon}</span>
                          <span className="suggestion-text"><strong>{s.title}</strong><small>{s.hint}</small></span>
                          <I.ChevronRightIcon size={16} className="suggestion-arrow" />
                        </button>
                      ))}
                    </div>
                  </div>
                )}

                {(currentConversationId ? messages.filter(m => m.conversation_id === currentConversationId) : messages).map((msg) => {
                  const failed = msg.text.startsWith('❌');
                  const needsDetail = msg.verdict === 'CLARIFY';
                  return (
                    <div key={msg.id} className={`msg-row ${msg.sender}`}>
                      <div className={`avatar ${msg.sender}`}>
                        {msg.sender === 'user' ? (employee.name || employee.id).slice(0, 1).toUpperCase() : <I.ShieldIcon size={17} />}
                      </div>
                      <div className="msg-body">
                        <div className={`bubble ${msg.sender} ${failed ? 'bubble-error' : ''}`}>
                          {msg.sender === 'agent' ? <Markdown text={msg.text} /> : <div className="user-text">{msg.text}</div>}
                          {msg.code_proposal && !msg.apply_result && (
                            <div className="proposal">
                              <div className="proposal-head">
                                <I.CodeIcon size={17} />
                                <strong>{msg.code_proposal.target_file}</strong>
                                <div className="proposal-tools">
                                  <button className="icon-btn" title="Copy code" onClick={() => copyText(msg.code_proposal!.content)}><I.CopyIcon size={16} /></button>
                                  <button className="icon-btn" title="Full preview" onClick={() => handlePreviewCode(msg.code_proposal!.content, msg.code_proposal!.target_file)}><I.ExternalIcon size={16} /></button>
                                </div>
                              </div>
                              {msg.code_proposal.target_file.toLowerCase().endsWith('.html') && msg.code_proposal.content.includes('<') && (
                                <div className="inline-preview">
                                  <div className="inline-preview-label">Live preview</div>
                                  <iframe title={`Preview of ${msg.code_proposal.target_file}`} srcDoc={msg.code_proposal.content} sandbox="allow-same-origin" />
                                </div>
                              )}
                              <div className="code-diff">
                                {msg.code_proposal.diff.split('\n').map((line, idx) => (
                                  <div key={idx} className={line.startsWith('+') && !line.startsWith('+++') ? 'diff-add' : line.startsWith('-') && !line.startsWith('---') ? 'diff-del' : line.startsWith('@@') ? 'diff-hunk' : 'diff-ctx'}>{line || ' '}</div>
                                ))}
                              </div>
                            </div>
                          )}
                          {msg.apply_result && (
                            <div className="status-card status-success"><I.CheckCircleIcon size={18} /><span>Applied <code>{msg.apply_result.target_file}</code> ({msg.apply_result.bytes} bytes) and ran validation.</span></div>
                          )}
                          {msg.test_result && (
                            <div className={`status-card ${msg.test_result.passed ? 'status-success' : 'status-error'}`}>
                              {msg.test_result.passed ? <I.CheckCircleIcon size={18} /> : <I.XCircleIcon size={18} />}
                              <span>{msg.test_result.command} — <strong>{msg.test_result.passed ? 'PASS' : 'FAIL'}</strong></span>
                            </div>
                          )}
                          {msg.data_result && msg.data_result.redacted_columns && msg.data_result.redacted_columns.length > 0 && (
                            <div className="status-card status-warn"><I.LockIcon size={16} /><span>Protected fields hidden: {msg.data_result.redacted_columns.join(', ')}</span></div>
                          )}
                          {msg.data_result && msg.data_result.rows && msg.data_result.rows.length > 0 && (
                            <div className="data-panel">
                              <div className="data-panel-head"><I.DatabaseIcon size={16} /><strong>{msg.data_result.dataset}</strong><span>{msg.data_result.row_count || msg.data_result.rows.length} rows</span></div>
                              <div className="table-wrap">
                                <table className="data-table">
                                  <thead><tr>{msg.data_result.columns.map(col => <th key={col}>{col}</th>)}</tr></thead>
                                  <tbody>{msg.data_result.rows.map((row, ri) => (
                                    <tr key={ri}>{msg.data_result!.columns.map(col => <td key={col}>{String(row[col] ?? '')}</td>)}</tr>
                                  ))}</tbody>
                                </table>
                              </div>
                            </div>
                          )}
                        </div>

                        {msg.verdict && (
                          <div className="msg-meta">
                            <span className={`verdict-pill verdict-${msg.verdict.toLowerCase()}`}>{verdictLabel(msg.verdict)}{msg.resumed ? ' · Resumed' : ''}</span>
                            {msg.reason && <span className="msg-reason">{msg.reason}</span>}
                            {msg.approval_id && <span className="approval-ref">{msg.approval_id}</span>}
                          </div>
                        )}

                        {needsDetail && (
                          <div className="quick-replies">
                            {quickReplies.map(q => <button key={q} onClick={() => void sendPrompt(q)}>{q}</button>)}
                          </div>
                        )}

                        {msg.code_proposal && !msg.apply_result && (
                          <div className="confirm-card">
                            <div className="confirm-title"><I.EditIcon size={17} /> Ready to apply <strong>{msg.code_proposal.target_file}</strong></div>
                            <div className="confirm-actions">
                              <button className="btn-primary btn-sm" onClick={() => setConfirmApplyMsg(msg)}>Review &amp; Apply</button>
                              <button className="btn-ghost btn-sm" onClick={() => setMessages(prev => [...prev, {
                                id: Date.now() + 4, text: 'No changes were applied. Let me know if you would like a different approach.',
                                sender: 'agent', verdict: 'DENY', reason: 'Change rejected by user',
                              }])}>Reject</button>
                            </div>
                          </div>
                        )}

                        {confirmApplyMsg && confirmApplyMsg.id === msg.id && (
                          <div className="confirm-card confirm-strong">
                            <div className="confirm-title"><I.ShieldIcon size={17} /> Confirm before editing</div>
                            <p>This will write <code>{confirmApplyMsg.code_proposal!.target_file}</code> into your authorized workspace. A backup is kept and validation runs afterwards.</p>
                            <div className="confirm-actions">
                              <button className="btn-primary btn-sm" onClick={() => handleApply(confirmApplyMsg)}>Confirm &amp; Apply</button>
                              <button className="btn-ghost btn-sm" onClick={() => setConfirmApplyMsg(null)}>Cancel</button>
                            </div>
                          </div>
                        )}
                      </div>
                    </div>
                  );
                })}

                {loading && (
                  <div className="msg-row agent">
                    <div className="avatar agent"><I.ShieldIcon size={17} /></div>
                    <div className="msg-body">
                      <div className="bubble agent progress-bubble">
                        <span className="spinner" />
                        <span>{progressStage}…</span>
                      </div>
                    </div>
                  </div>
                )}

                {pendingConfirm && (
                  <div className="confirm-card confirm-strong">
                    <div className="confirm-title"><I.ShieldIcon size={17} /> Confirm {pendingConfirm.operation}</div>
                    <p>This action is <strong>{pendingConfirm.operation.toLowerCase()}</strong> and will be checked by OrgGuard authorization. Continue?</p>
                    <div className="confirm-actions">
                      <button className="btn-primary btn-sm" onClick={() => { const p = pendingConfirm.prompt; setPendingConfirm(null); void sendPrompt(p); }}>Continue</button>
                      <button className="btn-ghost btn-sm" onClick={() => setPendingConfirm(null)}>Cancel</button>
                    </div>
                  </div>
                )}
                <div ref={messagesEndRef} />
              </div>
            </div>

            <form className="composer" onSubmit={handleSend}>
              <div className="composer-box">
                <textarea ref={textareaRef} rows={1} value={input}
                  onChange={(e) => {
                    setInput(e.target.value);
                    e.target.style.height = 'auto';
                    e.target.style.height = Math.min(e.target.scrollHeight, 150) + 'px';
                  }} onKeyDown={handleKeyDown}
                  placeholder="Ask anything about your department… (Enter to send, Shift+Enter for a new line)"
                  disabled={loading || !employee} aria-label="Message" />
                <button type="submit" className="send-btn" disabled={loading || !input.trim()} aria-label="Send message">
                  <I.SendIcon size={19} />
                </button>
              </div>
              {errMsg && <div className="composer-error" role="alert"><I.AlertIcon size={15} />{errMsg}</div>}
            </form>
          </main>

          {rightPanelOpen && (
            <aside className="right-panel" aria-label="Controls">
              <div className="panel-head"><h2>Controls</h2><button className="icon-btn" onClick={() => setRightPanelOpen(false)} aria-label="Close controls"><I.XIcon size={18} /></button></div>
              <div className="panel-scroll">
                <div className="panel-section">
                  <h3>AI Provider Status</h3>
                  <div className="kv-row"><span>Active Provider</span><strong>{aiModel || 'Offline'}</strong></div>
                  <div className="kv-row"><span>Primary</span><strong>{aiStatus?.primary_provider || 'none'}</strong></div>
                  <div className="kv-row"><span>Fallback</span><strong>{aiStatus?.fallback_enabled ? (aiStatus.fallback_activated ? 'Enabled · Active' : 'Enabled') : 'Disabled'}</strong></div>
                  <div className="provider-list">
                    {aiStatus && [...aiStatus.providers].sort((a, b) => a.priority - b.priority).map(p => (
                      <div key={p.name} className={`provider-item ${p.connected ? 'ok' : 'err'}`}>
                        <div className="provider-item-top"><span>#{p.priority} {p.name}</span><span className="provider-state">{p.connected ? 'Ready' : 'Failed'}</span></div>
                        <div className="provider-model">{p.model}</div>
                        {p.last_error && <div className="provider-error">{p.last_error.slice(0, 110)}</div>}
                      </div>
                    ))}
                  </div>
                </div>
                <div className="panel-section">
                  <h3>Pending Approvals ({pendingApprovalsCount})</h3>
                  {approvals.length === 0 ? <p className="empty-state">Nothing waiting for approval</p> : approvals.map(a => (
                    <div key={a.id} className="approval-card">
                      <div className="approval-id">{a.id}</div>
                      <div className="approval-detail"><strong>{a.employee_id}</strong> → <strong>{a.resource_id}</strong> ({a.operation})</div>
                      {a.reason && <div className="approval-reason">{a.reason}</div>}
                      <div className="approval-actions">
                        {hasPermission('approval:manage') ? (
                          <><button className="btn-primary btn-xs" onClick={() => handleApprove(a)} disabled={approvalsLoading}>Approve</button>
                            <button className="btn-ghost btn-xs" onClick={() => handleReject(a)} disabled={approvalsLoading}>Reject</button></>
                        ) : <span className="empty-state">Approver permission required</span>}
                      </div>
                    </div>
                  ))}
                </div>
                <div className="panel-section">
                  <h3>Notifications ({unreadCount} unread)</h3>
                  {notifications.length === 0 ? <p className="empty-state">You are all caught up</p> : notifications.slice(0, 5).map(n => (
                    <div key={n.id} className="notification-item">
                      <div className="notification-top"><strong>{n.approvalId || n.id}</strong><span>{n.status || 'pending'}</span></div>
                      <div>{n.employeeId} → {n.resourceId} ({n.operation})</div>
                    </div>
                  ))}
                </div>
              </div>
            </aside>
          )}
        </div>
      )}

      {/* Code preview modal */}
      {codePreviewOpen && (
        <div className="modal-overlay" onClick={() => setCodePreviewOpen(false)}>
          <div className="modal" onClick={e => e.stopPropagation()}>
            <div className="panel-head"><h3>Preview: {previewContent.title}</h3><button className="icon-btn" onClick={() => setCodePreviewOpen(false)} aria-label="Close preview"><I.XIcon size={18} /></button></div>
            <iframe title="Code preview" srcDoc={previewContent.html} sandbox="allow-same-origin allow-scripts" className="modal-iframe" />
          </div>
        </div>
      )}

      {/* Toasts */}
      <div className="toast-stack">
        {toasts.map(n => (
          <div key={n.id} className={`toast ${n.status || 'pending'}`}>
            <div className="toast-top"><strong>{n.status === 'approved' ? 'Approval approved' : n.status === 'rejected' ? 'Approval rejected' : 'Approval required'}</strong><span>{n.approvalId || n.id}</span></div>
            <div className="toast-body">{n.employeeId} → {n.resourceId} ({n.operation})</div>
            {n.status === 'pending' && hasPermission('approval:manage') && (
              <div className="toast-actions">
                <button className="btn-primary btn-xs" onClick={() => handleApprove({ id: n.approvalId || n.id, employee_id: n.employeeId || '', resource_id: n.resourceId || '', operation: n.operation || '', reason: n.reason || '', status: 'pending', requested_by: n.employeeId || '' })}>Approve</button>
                <button className="btn-ghost btn-xs" onClick={() => handleReject({ id: n.approvalId || n.id, employee_id: n.employeeId || '', resource_id: n.resourceId || '', operation: n.operation || '', reason: n.reason || '', status: 'pending', requested_by: n.employeeId || '' })}>Reject</button>
              </div>
            )}
          </div>
        ))}
      </div>
    </div>
  );
}

export default App;
