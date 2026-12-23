#!/usr/bin/env bash
set -euo pipefail
export PATH=/opt/go/bin:$PATH
export GOMODCACHE=/mnt/c/Users/X/go/pkg/mod
export GOCACHE=/home/x/.cache/go-build
# security regression targeted: auth/session/CSRF/TOTP/RBAC, audit tamper, canary, backup/tamper, TLS/proxy, helper root tests not requiring systemd
cd /mnt/d/Project/hy/implementation
go test -count=1 ./internal/app -run 'Test.*(Secret|Canary|TOTP|RBAC|Audit|Backup|Offline|Auth|Session|Key|Permission|CSRF)' -v
go test -count=1 ./internal/api -run 'Test.*(Security|RBAC|Authz|CSRF|Cookie|Header|Secret|Canary|Tenant|Rate|TOTP|Key)' -v
go test -count=1 ./internal/crypto ./internal/backup ./internal/release ./internal/helper -run 'Test.*(Tamper|Wrong|Symlink|TOTP|Rewrap|Envelope|Manifest|Bundle|Mode|Path|Shell|Insecure|Peer|Audit|Fuzz)' -v
echo SECURITY_REGRESSION_PASS
