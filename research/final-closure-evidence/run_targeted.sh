#!/usr/bin/env bash
set -euo pipefail
export PATH=/opt/go/bin:$PATH
export GOMODCACHE=/mnt/c/Users/X/go/pkg/mod
export GOCACHE=/home/x/.cache/go-build
cd /mnt/d/Project/hy/implementation
echo "=== install upgrade/rollback tests ==="
go test -count=1 -v ./internal/install -run 'TestUpgradeRollbackOnMigrationAndHealthFailure|TestAgentOnlyInstallUpgradeRollbackAndUninstall|TestUpgradeSuccessPreservesDataAndPreUpgradeBackup'
echo "=== server TLS/redirect tests ==="
go test -count=1 -v ./internal/server -run 'TestM13PanelHTTPRedirectToHTTPS|TestM13RedirectListenerRequiresTLSAndDistinctAddress|TestServeTLSAndCLIHelpers'
echo "=== SQLite rotation/retention/step-up tests ==="
go test -count=1 -v ./internal/app -run 'TestM13StepUp|TestM13Retention|TestM13MasterKeyRotation|TestM13Notification|TestM13CertRenew'
