# Agent Astra

<p align="center">
  <img src="assets/pipelock-lockup.svg" alt="Agent Astra" width="200">
</p>

<p align="center">
  <strong>Department-aware AI governance with human-in-the-loop approvals</strong>
</p>

<p align="center">
  <a href="#architecture"><img alt="Architecture" src="https://img.shields.io/badge/Architecture-Agent%20Astra-blue?style=flat-square"></a>
  <a href="#quick-start"><img alt="Quick Start" src="https://img.shields.io/badge/Quick%20Start-Run%20Now-green?style=flat-square"></a>
  <a href="#contributors"><img alt="Contributors" src="https://img.shields.io/badge/Contributors-5-blue?style=flat-square"></a>
  <a href="#license"><img alt="License" src="https://img.shields.io/badge/License-Apache%202.0-blue?style=flat-square"></a>
</p>

---

## Table of Contents

- [Overview](#overview)
- [Problem Statement](#problem-statement)
- [Solution](#solution)
- [Architecture](#architecture)
- [Authorization Model](#authorization-model)
- [Fail-Closed Rule](#fail-closed-rule)
- [System Components](#system-components)
- [Quick Start](#quick-start)
- [Login Credentials](#login-credentials)
- [Sample Request & Response](#sample-request--response)
- [Testing](#testing)
- [Team & Contributions](#team--contributions)
- [Repository Structure](#repository-structure)
- [License](#license)

---

## Overview

**Agent Astra** is a governance layer for AI agents built on Pipelock. It provides role-based access control (RBAC), department-level restrictions, and a human approval workflow so employees can safely query organizational data across department boundaries.

The system consists of two applications sharing a common OrgGuard API:

| Component | Port | Purpose | Authentication |
|-----------|------|---------|----------------|
| **Agent Astra Dashboard** | `:3000` | Governance console — employees, departments, roles, resources, audit events, approvals, live monitoring | Automatic (no login required) |
| **Agent Astra AI Agent Frontend** | `:3002` | Employee-facing chat interface — ask questions, request cross-department data | Employee ID + Access Token |
| **Agent Astra AI Agent Backend** | `:8081` | Chat processing, authorization, approval watcher | Employee ID + Access Token |
| **OrgGuard API** | `:8889` | Backend API serving organizational data and authorization decisions | Employee tokens via `ORGGUARD_EMPLOYEE_TOKENS` |

---

## Problem Statement

AI agents have access to organizational data but lack fine-grained controls over who can see what. An employee from Development should not be able to read HR or Finance records without explicit approval. Existing agent frameworks either expose everything or block everything — there is no middle ground that balances productivity with compliance.

## Solution

Agent Astra sits between employees and organizational data, enforcing:

- **Role-Based Access Control (RBAC)** — Department-scoped roles limit what each employee can access
- **Attribute-Based Access Control (ABAC)** — Resource-level policies for granular permissions
- **Human-in-the-loop approvals** — Cross-department requests require dashboard operator approval
- **Single-use approvals** — Each approval authorizes exactly one operation, then is consumed
- **Fail-closed security** — Any authorization error results in DENY

---

## Architecture

```mermaid
graph TB
    subgraph "Frontend Tier"
        Dashboard["Agent Astra Dashboard<br/>:3000"]
        AIFrontend["AI Agent Frontend<br/>:3002"]
    end

    subgraph "Backend Tier"
        AIBackend["AI Agent Backend<br/>:8081"]
        API["OrgGuard API<br/>:8889"]
    end

    subgraph "Data Tier"
        DB[("(orgguard.db)<br/>SQLite")]
    end

    Dashboard --> API
    AIFrontend --> AIBackend
    AIBackend --> API
    API --> DB
```

**Data flow:**
1. Employee logs into AI Agent with Employee ID + Access Token
2. Agent Backend validates token against OrgGuard API
3. Employee submits a query → Agent Backend checks RBAC/ABAC
4. If cross-department: approval request created → Dashboard operator approves/rejects
5. On approval: original task resumes automatically, result appears in employee's chat

---

## Authorization Model

### Four Verdicts

| Verdict | Meaning | Action |
|---------|---------|--------|
| **ALLOW** | Employee is authorized for the requested operation | Execute and return data |
| **DENY** | Employee is explicitly forbidden | Reject with no data disclosed |
| **REDACT** | Employee is partially authorized | Return redacted data only |
| **REQUIRE_APPROVAL** | Employee needs human approval for cross-department access | Pause, create approval request, await dashboard operator decision |

### Fail-Closed Rule

The authorization engine is **fail-closed by default**:

- Any error during authorization → **DENY**
- Unknown employee → **DENY**
- Mismatched token-to-employee binding → **DENY**
- Stale or expired token → **DENY**
- Explicit DENY policy → **always DENY**, cannot be overridden by approval
- Approval authorizes exactly **one** operation and is consumed after the first read

---

## System Components

### OrgGuard API (:8889)

Serves organizational data (employees, departments, roles, resources, audit events, approvals). Validates employee tokens and authorization decisions.

### AI Agent Backend (:8081)

Processes chat prompts, classifies intent, checks authorization, creates approval requests, watches for approval status changes, and resumes approved tasks automatically.

### Agent Astra Dashboard (:3000)

Governance console with automatic session bootstrap. Displays organizational statistics, manages approval requests, shows audit events, and provides live monitoring.

### AI Agent Frontend (:3002)

Employee chat interface requiring Employee ID + Access Token. Displays conversation history, approval status, and task resumption results.

---

## Quick Start

### Prerequisites

- Go 1.26+
- Node.js 18+
- PowerShell 5.1+

### Terminal 1 — OrgGuard API Backend (:8889)

```powershell
[System.Environment]::SetEnvironmentVariable("ORGGUARD_EMPLOYEE_TOKENS", "emp-dev-1:tk-dev1,emp-dev-2:tk-dev2,emp-hr-1:tk-hr1,emp-hr-2:tk-hr2,emp-fin-1:tk-fin1,emp-fin-2:tk-fin2,emp-test-1:tk-test1,emp-test-2:tk-test2", [System.EnvironmentVariableTarget]::Process)
[System.Environment]::SetEnvironmentVariable("ORGGUARD_SERVICE_TOKEN", "svc-orgguard-watcher", [System.EnvironmentVariableTarget]::Process)
& ".\orgguard-api.exe" -listen 127.0.0.1:8889 -token test-token -db-path data\orgguard.db -business-db data\orgguard_business.db -workspace agent-workspace -seed demo
```

Wait for: `OrgGuard API listening on 127.0.0.1:8889 (seed=demo, bound employees=8)`

### Terminal 2 — Agent Astra Dashboard Frontend (:3000)

```powershell
cd frontend
npx serve -s dist -l 3000
```

Open: **http://localhost:3000** — authenticates automatically, no login required.

### Terminal 3 — AI Agent Backend (:8081)

```powershell
cd agent-server
& .\agent-server.exe
```

Wait for: `OrgGuard AI agent server starting on :8081`

### Terminal 4 — AI Agent Frontend (:3002)

```powershell
cd agent-frontend
npm run build
npx serve -s build -l 3002
```

Open: **http://localhost:3002**

---

## Login Credentials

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

---

## Sample Request & Response

### Login Request

```json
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

### Cross-Department Request (REQUIRE_APPROVAL)

```json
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

After an approver approves via the Agent Astra Dashboard, the original task resumes automatically and the data appears in the employee's chat.

---

## Testing

### Backend Tests (Go)

```powershell
cd agent-server
go test -v -count=1 ./...
```

Expected output: All tests PASS.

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

---

## Team & Contributions

See [CONTRIBUTIONS.md](CONTRIBUTIONS.md) for the full team breakdown, individual contributions, and commit links.

| Member | Roll Number | Role |
|--------|-------------|------|
| Ponnuru Venkata Naga Sai Nikitha | 23KQ1A6199 | Research, Literature Review & Documentation |
| Kurra Venkata Sai Baba | 23KQ1A61B0 | Pipelock Setup & Integration |
| Pathan Mahamad Khaleel | 23KQ1A61B9 | Employee & Department Data, Database |
| Janga Prasanna | 23KQ1A6172 | Authorization Engine |
| D Surya Prakash Rao | 23KQ1A61A2 | Web Dashboard & Testing |

**Guide:** G. Shreedevi, Assistant Professor

---

## Repository Structure

```
Agent Astra Repository
├── README.md                          # Project documentation (this file)
├── CONTRIBUTIONS.md                   # Team contribution summary
├── agent-server/                      # AI Agent Go backend
├── agent-frontend/                    # AI Agent React frontend
├── frontend/                          # Agent Astra Dashboard React frontend
├── members/                           # Per-student workspaces
│   ├── 23KQ1A6199_ponnuru_venkata_naga_sai_nikitha/
│   ├── 23KQ1A61B0_kurra_venkata_sai_baba/
│   ├── 23KQ1A61B9_pathan_mahamad_khaleel/
│   ├── 23KQ1A6172_janga_prasanna/
│   └── 23KQ1A61A2_d_surya_prakash_rao/
├── literature_review/                 # Research and literature survey
├── code/                              # Source code organization
├── report/                            # Project reports
├── ppt/                               # Presentation slides
├── dataset_links/                     # External dataset references
├── docs/                              # Documentation and diagrams
│   └── images/                        # UI screenshots and architecture diagrams
├── internal/                          # Pipelock internal packages
├── cmd/                               # Pipelock CLI entry points
├── enterprise/                        # Pipelock multi-agent features
├── sdk/                               # Pipelock reference verifiers
├── scripts/                           # CI, release, E2E tooling
├── test/                              # Test harnesses
├── config/                            # Configuration files
├── data/                              # SQLite databases (gitignored)
├── .gitignore                         # Git ignore rules
└── LICENSE                            # Apache 2.0
```

---

## License

Agent Astra core is licensed under the **Apache License 2.0**.

Built on Pipelock — https://github.com/pipelab-org/pipelock