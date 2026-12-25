### Added

- **The single cloud node can answer direct names.** With a target's `DIRECT_DOMAINS` set, a
  deploy runs the direct-name domains' name server on the node, writes their certificates'
  settings and opens port 53. Without it nothing changes. The owner's steps are in
  [docs/cloud-single-node.md](docs/cloud-single-node.md), "Direct names".
