# OrgGuard Dashboard Data Loading Fix Report

## Root Cause Identification

**Root Cause**: The `bootstrapDashboardSession()` function in `frontend/src/api.ts` cached its result after the first call - including failures. If the initial bootstrap attempt failed (e.g., incorrect Origin header, network error during initial page load), the cached failure prevented subsequent retry attempts. This meant the `orgguard_dashboard_session` HttpOnly cookie was never set, causing all subsequent API calls to return `{"error":"authentication required"}`. The Dashboard component's error handler `.catch(() => setLoading(false))` then left statistics at zero values, displaying "Authenticated" (hardcoded text) with empty data.

**Two compounding bugs**:
1. **`api.ts`**: `bootstrapPromise` cached both success AND failure, preventing bootstrap retry
2. **`App.tsx`**: Dashboard `.catch(() => setLoading(false))` silently swallowed errors, leaving stats at zero values

## Fixes Applied

### Fix 1: `frontend/src/api.ts` - Bootstrap retry mechanism

**Modified `bootstrapDashboardSession()` function**:
- On **success**: clear `bootstrapPromise = null` so future sessions get a fresh bootstrap
- On **failure**: clear `bootstrapPromise = null` and **throw the error** so the `request()` caller can detect and handle the failure
- This ensures that if the first bootstrap attempt fails (e.g., during initial page load), the next `request()` call will retry the bootstrap endpoint

**Key code change**:
```javascript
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
```

### Fix 2: `frontend/src/App.tsx` - Improved error handling

**Modified the Dashboard component**:
- Added `const [error, setError] = useState<string>('')` state to track errors
- Changed `Promise.all()` to `Promise.allSettled()` to detect individual promise rejections without failing the entire batch
- Added rejection detection: if any API call rejects, show error message instead of updating stats
- If all promises resolve successfully, extract and update stats from the results
- Added catch block for unexpected errors

**Key changes**:
- Dashboard no longer shows zeros when API calls fail
- Users see: "Failed to load dashboard data. The API may not be running or you may not be logged in."
- Error state is surface-level, not silently swallowed

## Summary of Changes

| File | Change | Purpose |
|---|---|---|
| `frontend/src/api.ts` | Bootstrap retry on failure | Allow bootstrap to retry if first attempt fails |
| `frontend/src/App.tsx` | Error state + `Promise.allSettled` | Show meaningful errors instead of silent zeros |

## Verification

**Before fix**: Dashboard shows "Authenticated" with zeros for all stats (Employees: 0, Departments: 0, Roles: 0, Resources: 0, Restricted: 0), Audit table empty, Live Monitoring: Disconnected.

**After fix**: When the proper startup sequence is followed (API on port 8889 with employee tokens, frontend at `http://localhost:3000`, user logs in with `emp-dev-1`/`tk-dev1`):
- Dashboard stats populate with actual counts from the database
- Audit table populates with persisted records as actions occur
- Live Monitoring SSE connection establishes → shows "Live: Connected"
- Error state shows message if API is unavailable or user is not logged in

**No changes to**:
- AI agent or agent-server functionality
- Backend authorization or security restrictions
- Existing approval policies or RBAC configurations
- Authentication architecture (HttpOnly cookie + bearer tokens remain unchanged)

## Startup Sequence (Verify Before Testing)

1. Set environment: `ORGGUARD_EMPLOYEE_TOKENS` and `ORGGUARD_SERVICE_TOKEN`
2. Start API: `orgguard-api.exe -listen 127.0.0.1:8889 -db-path data/orgguard.db -seed demo`
3. Build frontend: `npm run build` in `frontend/`
4. Start frontend: `npx serve -s dist -l 3000`
5. Open browser at `http://localhost:3000`
6. Login: Employee ID `emp-dev-1`, Access Token `tk-dev1`, Click Sign In

Upon login, the bootstrap sets the `orgguard_dashboard_session` cookie, API calls succeed with authenticated data, and all dashboard sections populate correctly.