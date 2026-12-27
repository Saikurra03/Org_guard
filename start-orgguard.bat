@echo off
setlocal

set PATH=C:\g\go\bin;%PATH%
set GOROOT=C:\g\go

echo ========================================
echo  OrgGuard Startup Script
echo ========================================

REM Build backend if needed
if not exist "C:\g\go\bin\pipelock.exe" (
    echo [1/3] Building Pipelock backend...
    go build -o C:\g\go\bin\pipelock.exe ./cmd/pipelock
    if errorlevel 1 (
        echo ERROR: Failed to build Pipelock
        pause
        exit /b 1
    )
) else (
    echo [1/3] Pipelock backend ready.
)

REM Build frontend if needed
if not exist "frontend\dist\index.html" (
    echo [2/3] Building frontend...
    cd frontend
    npm install >nul 2>&1
    npm run build
    if errorlevel 1 (
        echo ERROR: Frontend build failed
        cd ..
        pause
        exit /b 1
    )
    cd ..
) else (
    echo [2/3] Frontend ready.
)

REM Generate config if needed
if not exist "pipelock.yaml" (
    echo [3/3] Generating Pipelock config...
    pipelock init --output ./pipelock.yaml >nul 2>&1
) else (
    echo [3/3] Config ready.
)

echo.
echo ========================================
echo  Starting OrgGuard...
echo ========================================
echo  Backend:  http://127.0.0.1:8888
echo  Frontend: http://localhost:3000
echo ========================================
echo  Login with bearer token: test-token
echo ========================================
echo.

REM Start backend in a new window
start "Pipelock Backend" cmd /k "set PATH=C:\g\go\bin;%%PATH%% && set GOROOT=C:\g\go && pipelock.exe run --config ./pipelock.yaml --listen 127.0.0.1:8888 --orgguard-bearer-token test-token"

REM Wait a moment for backend to start
timeout /t 3 /nobreak >nul

REM Start frontend
start "OrgGuard Frontend" cmd /k "cd frontend && npx serve -s dist -l 3000"

echo.
echo Both windows should be open. Check the command windows above.
echo If you don't see them, the processes may have started in the background.
echo.
pause
