#!/usr/bin/env bash
# Root runner for M3 helper integration tests. The test binary must be
# cross-compiled first (see implementation/scripts/m3-linux-tests.ps1).
set -u
cd /mnt/d/Project/hy/implementation
export H2MP_M3_ROOT_TESTS=1
./dist/helper.test -test.v -test.count=1
RC=$?
echo "M3_ROOT_TEST_RC=$RC"
exit "$RC"