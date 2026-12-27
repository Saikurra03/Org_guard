# Agent Astra

> **Department-aware AI governance with human-in-the-loop approvals.**  
> Agent Astra is a governance layer for AI agents built on Pipelock. It provides role-based access control (RBAC), department-level restrictions, and a human approval workflow so employees can safely query organizational data across department boundaries.

## Problem

AI agents have access to organizational data but lack fine-grained controls over who can see what. An employee from Development should not be able to read HR or Finance records without explicit approval. Existing agent frameworks either expose everything or block everything — there is no middle ground that balances productivity with compliance.

## What We Built

Agent Astra consists of two applications sharing a common OrgGuard API:

| Component | Port | Purpose | Authentication |
|-----------|------|---------|----------------|
| Agent Astra Dashboard | :3000 | Governance console — employees, departments, roles, resources, audit events, approvals, live monitoring | Automatic (no login required) |
| Agent Astra AI Agent Frontend | :3002 | Employee-facing chat interface — ask questions, request cross-department data | Employee ID + Access Token |
| Agent Astra AI Agent Backend | :8081 | Chat processing, authorization, approval watcher | Employee ID + Access Token |
| OrgGuard API | :8889 | Backend API serving organizational data and authorization decisions | Employee tokens via `ORGGUARD_EMPLOYEE_TOKENS` |

## What We Reused

- **Pipelock** (https://github.com/pipelab-org/pipelock) — the underlying AI agent firewall engine for traffic mediation, scanning, DLP, prompt injection detection, and signed action receipts.
- **Pipelock orgguard-api** — the backend API that serves employee, department, role, resource, and audit data.
- **Pipelock agent-server / agent-frontend** — the AI Agent chat backend and React frontend.
- **Pipelock frontend** — the Agent Astra Dashboard React application.

## Authorization Verdicts

The authorization engine returns one of four verdicts for every request:

| Verdict | Meaning | Action |
|---------|---------|--------|
| **ALLOW** | Employee is authorized for the requested operation | Execute and return data |
| **DENY** | Employee is explicitly forbidden | Reject with no data disclosed |
| **REDACT** | Employee is partially authorized | Return redacted data only |
| **REQUIRE_APPROVAL** | Employee needs human approval for cross-department access | Pause, create approval request, await dashboard operator decision |

## Fail-Closed Rule

The authorization engine is **fail-closed by default**:
- Any error during authorization → **DENY**
- Unknown employee → **DENY**
- Mismatched token-to-employee binding → **DENY**
- Stale or expired token → **DENY**
- Explicit DENY policy → **always DENY**, cannot be overridden by approval
- Approval is required for cross-department access when policy is `REQUIRE_APPROVAL`; approval authorizes exactly **one** operation and is consumed after the first read

## What Is Not Done Yet

- AI provider fallback when primary provider is unavailable (falls back to deterministic database results only)
- Multi-agent fleet coordination (Conductor)
- Per-agent coverage certificates
- Fleet audit sink
- Advanced SIEM integration beyond webhook/syslog

## UI Screenshots

![Agent Astra Dashboard](docs/images/dashboard.png)  
*Agent Astra Dashboard showing employee count, departments, roles, and resources.*

![Agent Astra AI Agent Login](docs/images/login.png)  
*AI Agent login page requiring Employee ID and Access Token.*

![Agent Astra Approval Workflow](docs/images/approval.png)  
*Approvals dashboard showing pending cross-department requests.*

> **Note:** Screenshot files are provided by the submission team. Place them under `docs/images/` with the names referenced above.

## Setup and Run

### Prerequisites

- Go 1.26+
- Node.js 18+
- PowerShell 5.1+

### Step 1 — Start OrgGuard API Backend (:8889)

Open **Terminal 1**:

```powershell
[System.Environment]::SetEnvironmentVariable("ORGGUARD_EMPLOYEE_TOKENS", "emp-dev-1:tk-dev1,emp-dev-2:tk-dev2,emp-hr-1:tk-hr1,emp-hr-2:tk-hr2,emp-fin-1:tk-fin1,emp-fin-2:tk-fin2,emp-test-1:tk-test1,emp-test-2:tk-test2", [System.EnvironmentVariableTarget]::Process)
[System.Environment]::SetEnvironmentVariable("ORGGUARD_SERVICE_TOKEN", "svc-orgguard-watcher", [System.EnvironmentVariableTarget]::Process)
& ".\orgguard-api.exe" -listen 127.0.0.1:8889 -token test-token -db-path data\orgguard.db -business-db data\orgguard_business.db -workspace agent-workspace -seed demo
```

Wait for: `OrgGuard API listening on 127.0.0.1:8889 (seed=demo, bound employees=8)`

### Step 2 — Start Agent Astra Dashboard Frontend (:3000)

Open **Terminal 2**:

```powershell
cd frontend
npx serve -s dist -l 3000
```

Open: **http://localhost:3000** — authenticates automatically, no login required.

### Step 3 — Start Agent Astra AI Agent Backend (:8081)

Open **Terminal 3**:

```powershell
cd agent-server
& .\agent-server.exe
```

Wait for: `OrgGuard AI agent server starting on :8081`

### Step 4 — Start Agent Astra AI Agent Frontend (:3002)

Open **Terminal 4**:

```powershell
cd agent-frontend
npm run build
npx serve -s build -l 3002
```

Open: **http://localhost:3002**

### Login Credentials

| Employee ID | Access Token | Department |
|-------------|--------------|------------|
| emp-dev-1 | tk-dev1 | Development |
| emp-dev-2 | tk-dev2 | Development |
| emp-hr-1 | tk-hr1 | Human Resources |
| emp-hr-2 | tk-hr2 | Human Resources |
| emp-fin-1 | tk-fin1 | Finance |
| emp-fin-2 | tk-fin2 | Finance |
| emp-test-1 | tk-test1 | Testing |
| emp-test-2 | tk-test2 | Testing |

### Sample Request and Response

**Request** (AI Agent, `emp-dev-1` requests Finance data):

```
POST /login
{"employee_id": "emp-dev-1", "token": "tk-dev1"}
```

**Response:**

```json
{
  "employee_id": "emp-dev-1",
  "name": "Lead Developer",
  "department_id": "dept-dev",
  "valid": true,
  "permissions": ["resource:read", "resource:write"]
}
```

**Cross-department request** (Development employee asks for Finance data):

```
POST /chat
{"employee_id": "emp-dev-1", "token": "tk-dev1", "prompt": "Show me finance reports"}
```

**Response:**

```json
{
  "verdict": "REQUIRE_APPROVAL",
  "result": "Approval required. Please ask your manager to approve this request."
}
```

After an approver approves via the Agent Astra Dashboard, the original task resumes automatically and the Finance data appears in `emp-dev-1`'s chat.

## Running Tests

### Backend Tests (Go)

```powershell
cd agent-server
go test -v -count=1 ./...
```

Expected output: All tests PASS (approximately 33 seconds).

### Frontend Build

```powershell
cd frontend
npm run build
```

```powershell
cd agent-frontend
npm run build
```

Both should compile successfully with no errors.

## Team and Contributions

See [CONTRIBUTIONS.md](CONTRIBUTIONS.md) for the full team breakdown, individual contributions, and commit links.

## Repository Structure

```
Agent Astra Repository
├── agent-server/          OrgGuard AI Agent Go backend (chat, authorization, approval watcher)
├── agent-frontend/        OrgGuard AI Agent React frontend
├── frontend/              Agent Astra Dashboard React frontend
├── cmd/                   Pipelock CLI entry points (unchanged)
├── internal/              Pipelock internal packages (unchanged)
├── enterprise/            Pipelock multi-agent features (unchanged)
├── sdk/                   Pipelock reference verifiers (unchanged)
├── docs/                  Documentation and images
│   └── images/            UI screenshots (dashboard.png, login.png, approval.png)
├── scripts/               CI, release, E2E tooling (unchanged)
├── test/                  Test harnesses and scripts
├── data/                  SQLite databases (gitignored)
├── members/               Team member workspaces
│   ├── 23KQ1A6199_ponnuru_venkata_naga_sai_nikitha/
│   ├── 23KQ1A61B0_kurra_venkata_sai_baba/
│   ├── 23KQ1A61B9_pathan_mahamad_khaleel/
│   ├── 23KQ1A6172_janga_prasanna/
│   └── 23KQ1A61A2_d_surya_prakash_rao/
├── literature_review/     Research and literature survey
├── code/                  Source code organization
├── report/                Project reports
├── ppt/                   Presentation slides
├── dataset_links/         External dataset references
├── CONTRIBUTIONS.md       Team contribution summary with commit links
└── .gitignore             Git ignore rules
```

---

*Agent Astra — Built on Pipelock. Department-aware AI governance with human-in-the-loop approvals.*