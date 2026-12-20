# Deployment Assets

- **M3 slice:** hardened systemd unit templates are embedded in the helper binary
  (`internal/helper/units/`) and installed by `h2mp-helper install`:
  `h2mp-helper.service` (root, typed RPC), `h2mp-server.service` (unprivileged
  `h2mp` user), and `h2mp-instance@.service` (unprivileged `hysteria` template).
- `h2mp-helper install` creates fixed directories and optional fixed service
  users; it never copies arbitrary binaries or executes user-controlled shell.
- Full signed installer/update/uninstall pipeline and distro matrix remain
  **M11/G-B17/G-C13/G-D03**, not M3.
- Architectural boundary: only `h2mp-helper` may run as root;
  `h2mp-server`, `h2mp-agent`, `h2mp-authd`, and Hysteria cores must run
  unprivileged; no arbitrary shell execution; package/artifact signatures and
  hashes are verified before install/swap.
- No production deployment is authorized or performed by M3 evidence.
