# Deployment Assets (M0 placeholder)

- No systemd units, installer scripts, service users, firewall rules, or container files are included in M0.
- Planned native Linux/systemd deployment and signed installer/update pipeline begin in M3/M11 after gates G-B17, G-B22, G-C13 and supporting root VM tests.
- Architectural boundary: only `h2mp-helper` may run as root; `h2mp-server`, `h2mp-agent`, `h2mp-authd`, and Hysteria cores must run unprivileged; no arbitrary shell execution; package/artifact signatures and hashes are verified before install/swap.
- No deployment is authorized or performed in M0.
