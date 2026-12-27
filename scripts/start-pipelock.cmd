cd C:\Users\saiku\Downloads\pipelock-main
pipelock.exe run --config ./pipelock.yaml --listen 127.0.0.1:8888 --orgguard-enabled --orgguard-db-path ./data/orgguard.db --orgguard-bearer-token test-token --orgguard-trusted-proxy-secret mysecret
